package internal_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var forbiddenSQLPattern = regexp.MustCompile(`(?is)\b(SELECT\s+[^;]+?\s+FROM\s+(runtime_|agent_runtime_)\w*|SELECT\s+[^;]*?\bnextval\s*\(|INSERT\s+INTO\s+(runtime_|agent_runtime_)\w*|UPDATE\s+(runtime_|agent_runtime_)\w*\s+SET\b|DELETE\s+FROM\s+(runtime_|agent_runtime_)\w*|CREATE\s+TABLE\b|ALTER\s+TABLE\b|DROP\s+TABLE\b)`)

// TestRuntimeCleanDDDLayerBoundaries enforces the 4-layer Hexagonal Clean DDD
// import rules across services/agent-runtime/internal/{domain,app,adapter,infra},
// verifies that no flat non-test .go files remain in internal/, forbids func init()
// global backdoors, and enforces that all SQL queries reside strictly in infra/pg.
func TestRuntimeCleanDDDLayerBoundaries(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read internal dir: %v", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".go") && !strings.HasSuffix(entry.Name(), "_test.go") {
			t.Errorf("flat non-test .go file %q is forbidden in internal/; move into domain, app, adapter, or infra", entry.Name())
		}
	}

	fset := token.NewFileSet()
	packages := []struct {
		dir     string
		allowed func(imp string) bool
		rule    string
	}{
		{
			dir: "domain",
			allowed: func(imp string) bool {
				return !strings.Contains(imp, ".") && !strings.HasPrefix(imp, "teamie/")
			},
			rule: "domain layer must only import Go standard library packages",
		},
		{
			dir: "app",
			allowed: func(imp string) bool {
				if imp == "teamie/services/agent-runtime/internal/domain" {
					return true
				}
				return !strings.Contains(imp, ".") && !strings.HasPrefix(imp, "teamie/")
			},
			rule: "app layer must only import Go standard library and internal/domain",
		},
		{
			dir: "adapter/rpc",
			allowed: func(imp string) bool {
				return !strings.HasPrefix(imp, "teamie/services/agent-runtime/internal/infra")
			},
			rule: "adapter layer must not import infra layer directly",
		},
		{
			dir: "adapter/http",
			allowed: func(imp string) bool {
				return !strings.HasPrefix(imp, "teamie/services/agent-runtime/internal/infra")
			},
			rule: "adapter layer must not import infra layer directly",
		},
		{
			dir: "adapter/worker",
			allowed: func(imp string) bool {
				return !strings.HasPrefix(imp, "teamie/services/agent-runtime/internal/infra")
			},
			rule: "adapter layer must not import infra layer directly",
		},
		{
			dir: "infra/pg",
			allowed: func(imp string) bool {
				return !strings.HasPrefix(imp, "teamie/services/agent-runtime/internal/adapter") &&
					!strings.HasPrefix(imp, "teamie/services/agent-runtime/internal/app") &&
					!strings.HasPrefix(imp, "github.com/cloudwego/eino")
			},
			rule: "infra/pg must not import adapter, app, or github.com/cloudwego/eino",
		},
		{
			dir: "infra/eino",
			allowed: func(imp string) bool {
				return !strings.HasPrefix(imp, "teamie/services/agent-runtime/internal/adapter") &&
					!strings.HasPrefix(imp, "teamie/services/agent-runtime/internal/app") &&
					!strings.HasPrefix(imp, "teamie/services/agent-runtime/internal/infra/pg") &&
					!strings.HasPrefix(imp, "github.com/jackc/pgx")
			},
			rule: "infra/eino must not import adapter, app, infra/pg, or github.com/jackc/pgx (all SQL belongs in infra/pg)",
		},
		{
			dir: "infra/rpcclient",
			allowed: func(imp string) bool {
				return !strings.HasPrefix(imp, "teamie/services/agent-runtime/internal/adapter") &&
					!strings.HasPrefix(imp, "teamie/services/agent-runtime/internal/app")
			},
			rule: "infra layer must not import adapter or app layers",
		},
	}

	for _, pkg := range packages {
		pkgEntries, err := os.ReadDir(pkg.dir)
		if err != nil {
			t.Fatalf("read dir %s: %v", pkg.dir, err)
		}
		for _, entry := range pkgEntries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			fullPath := filepath.Join(pkg.dir, entry.Name())
			src, err := os.ReadFile(fullPath)
			if err != nil {
				t.Fatalf("read %s: %v", fullPath, err)
			}
			file, err := parser.ParseFile(fset, fullPath, src, 0)
			if err != nil {
				t.Fatalf("parse %s: %v", fullPath, err)
			}
			for _, spec := range file.Imports {
				imp := strings.Trim(spec.Path.Value, `"`)
				if !pkg.allowed(imp) {
					t.Errorf("%s imports forbidden package %q (%s)", fullPath, imp, pkg.rule)
				}
			}
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if ok && fn.Recv == nil && fn.Name.Name == "init" {
					t.Errorf("%s defines forbidden func init(); wire dependencies explicitly", fullPath)
				}
			}
			if pkg.dir != "infra/pg" {
				ast.Inspect(file, func(n ast.Node) bool {
					switch node := n.(type) {
					case *ast.BasicLit:
						if node.Kind == token.STRING {
							if lit, unqErr := strconv.Unquote(node.Value); unqErr == nil {
								if match := forbiddenSQLPattern.FindString(lit); match != "" {
									t.Errorf("%s contains raw SQL %q; all SQL queries must reside in internal/infra/pg", fullPath, match)
								}
							}
						}
					case *ast.CallExpr:
						if pkg.dir == "infra/eino" {
							if sel, ok := node.Fun.(*ast.SelectorExpr); ok {
								switch sel.Sel.Name {
								case "Exec", "Query", "QueryRow":
									if isRawDBSelector(sel.X) {
										t.Errorf("%s invokes raw SQL helper .%s(); move query into internal/infra/pg", fullPath, sel.Sel.Name)
									}
								}
							}
						}
					}
					return true
				})
			}
		}
	}
}

func isRawDBSelector(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.SelectorExpr:
		return e.Sel.Name == "DB"
	case *ast.CallExpr:
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Repo" {
			return true
		}
	}
	return false
}

func TestForbiddenSQLPatternCatchesViolations(t *testing.T) {
	violations := []string{
		`SELECT count(*) FROM runtime_inputs WHERE agent_id=$1`,
		"SELECT id\nFROM runtime_runs\nWHERE state='running'",
		`SELECT (90000000000000000000::numeric+nextval('runtime_notification_input_seq'))::text`,
		`INSERT INTO runtime_inputs(agent_id,event_id,payload,notification_id) VALUES($1,$2,$3,$4)`,
		`UPDATE runtime_runs SET state='done' WHERE id=$1`,
		`DELETE FROM runtime_checkpoints WHERE checkpoint_id=$1`,
		`CREATE TABLE runtime_temp(id text)`,
		`ALTER TABLE runtime_runs ADD COLUMN x text`,
		`DROP TABLE runtime_temp`,
		`SELECT max(version) FROM agent_runtime_schema_migrations`,
	}
	for _, sample := range violations {
		if !forbiddenSQLPattern.MatchString(sample) {
			t.Errorf("expected forbiddenSQLPattern to catch SQL violation: %q", sample)
		}
	}

	benign := []string{
		"runtime_clock",
		"runtime_disabled",
		"select the recovery path from memory",
		"update runtime configuration via control plane",
		"delete runtime schedule using tool",
	}
	for _, sample := range benign {
		if forbiddenSQLPattern.MatchString(sample) {
			t.Errorf("unexpected false positive from forbiddenSQLPattern on %q", sample)
		}
	}
}
