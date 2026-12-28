package eino

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestRuntimeV14PreservesV13ExecutionAndRejectsV13Startup(t *testing.T) {
	dsn, raw := runtimeMigrationDatabase(t)
	ctx := context.Background()
	oldDDL := schemaSQL + schemaV2SQL + schemaV3SQL + contextArchiveSchemaSQL + contextRecoverySchemaSQL + schemaV4SQL + schemaV5SQL + schemaV6SQL + schemaV7SQL + schemaV8SQL + schemaV9SQL + schemaV10SQL + schemaV11SQL + schemaV12SQL + schemaV13SQL
	if _, err := raw.Exec(ctx, `SET teamie.runtime_writer_schema='13';`+oldDDL); err != nil {
		t.Fatal(err)
	}
	agent, runID, attempt := uuid.NewString(), uuid.NewString(), uuid.NewString()
	baseBudget, err := os.ReadFile("../../../../../ops/fixtures/runtime-context-budget-schedule-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var oldMap map[string]any
	if err = json.Unmarshal(baseBudget, &oldMap); err != nil {
		t.Fatal(err)
	}
	oldMap["directMessages"] = true
	v13Raw, _ := json.Marshal(oldMap)
	_, canonical, err := canonicalContextPolicy(contextProfileV1, v13Raw)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint := checkpointMetadata{Version: nativeRuntimeVersion, Revision: 1, RunID: runID, Attempt: attempt, Targets: []string{"model"}, ToolProfile: currentToolProfile, ContextProfile: contextProfileV1, ContextBudgetHash: digest(canonical)}
	metadata, _ := json.Marshal(checkpoint)
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO runtime_agents(agent_id,cursor) VALUES($1,42)`, []any{agent}},
		{`INSERT INTO runtime_runs(id,agent_id,input_key,input_json,attempt_id,context_profile,context_budget,context_head,acceptance_head) VALUES($1,$2,'frozen-v13-pre-conversational','[{"eventId":"42","body":"unchanged source"}]',$3,$4,$5,0,0)`, []any{runID, agent, attempt, contextProfileV1, canonical}},
		{`INSERT INTO runtime_inputs(agent_id,event_id,payload,run_id,state) VALUES($1,42,'{"eventId":"42","body":"unchanged source"}',$2,'processing')`, []any{agent, runID}},
		{`INSERT INTO runtime_model_calls(run_id,step,request_hash,response) VALUES($1,1,'old-v13-request-hash','old-v13-model-response')`, []any{runID}},
		{`INSERT INTO runtime_tool_calls(run_id,call_id,name,request_hash,result) VALUES($1,'old-v13-send','im_send_message','old-v13-tool-hash','old-v13-send-receipt')`, []any{runID}},
		{`INSERT INTO runtime_checkpoints(checkpoint_id,payload,metadata) VALUES($1,'old-v13-native-checkpoint',$2)`, []any{"turnloop:" + agent, metadata}},
		{`INSERT INTO runtime_context_recoveries(run_id,model_step,context_profile,request_hash,streaming,error_code,decision_version,decision_json) VALUES($1,2,$2,'old-v13-recovery-hash',false,'context_overflow',1,jsonb_build_object('version',1,'action','compact_prefix','budget',$3::jsonb))`, []any{runID, contextProfileV1, canonical}},
	} {
		if _, err = raw.Exec(ctx, statement.query, statement.args...); err != nil {
			t.Fatal(err)
		}
	}
	before := runtimeExecutionSnapshot(t, raw)
	current, err := openTestStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer current.DB.Close()
	if after := runtimeExecutionSnapshot(t, raw); after != before {
		t.Fatal("schema 14 migration changed old Run, input, receipt or checkpoint bytes")
	}
	var ledger, protocol string
	if err = current.DB.QueryRow(ctx, `SELECT string_agg(version::text,',' ORDER BY version),current_setting('teamie.runtime_writer_schema') FROM agent_runtime_schema_migrations`).Scan(&ledger, &protocol); err != nil || ledger != "1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17" || protocol != "17" {
		t.Fatal("schema-13 reader was not fenced by the new ledger/protocol", ledger, protocol, err)
	}
	oldRun := &Run{ID: runID, toolProfile: currentToolProfile, ContextProfile: contextProfileV1, ContextBudget: canonical}
	parsedOld, err := ParseContextBudgetSnapshot(oldRun.ContextBudget)
	if err != nil || parsedOld.ConversationalStyle || !resumeCompatibleForRun(&checkpoint, 1, oldRun) {
		t.Fatal("schema 14 writer fence invalidated an old v13 native checkpoint or enabled conversationalStyle on an old Run")
	}
	withoutStyle, err := newRunContextBudget(1_000_000, runContextBudgetOptions{FileDelivery: true, StructuredMentions: true, WebSearch: true, ScheduledWakeups: true, DirectMessages: true})
	if err != nil || strings.Contains(string(withoutStyle), "conversationalStyle") {
		t.Fatal("omitted conversationalStyle flag changed historical budget snapshot bytes", string(withoutStyle), err)
	}
	withStyle, err := newRunContextBudget(1_000_000, runContextBudgetOptions{FileDelivery: true, StructuredMentions: true, WebSearch: true, ScheduledWakeups: true, DirectMessages: true, ConversationalStyle: true})
	if err != nil {
		t.Fatal(err)
	}
	parsedStyle, err := ParseContextBudgetSnapshot(withStyle)
	if err != nil || !parsedStyle.ConversationalStyle || !parsedStyle.DirectMessages || !parsedStyle.ScheduledWakeups || !parsedStyle.WebSearch || !parsedStyle.FileDelivery || !parsedStyle.StructuredMentions || !parsedStyle.EventDrivenInputs {
		t.Fatal("new Run admission did not freeze conversationalStyle in budget snapshot", parsedStyle, err)
	}
	if _, err = current.DB.Exec(ctx, `INSERT INTO runtime_runs(id,agent_id,input_key,input_json,attempt_id,context_profile,context_budget) VALUES($1,$2,'new-v14-style-budget','[]',$3,$4,$5)`, uuid.NewString(), agent, uuid.NewString(), contextProfileV1, withStyle); err != nil {
		t.Fatal(err)
	}
	if _, err = raw.Exec(ctx, `UPDATE runtime_agents SET cursor=43 WHERE agent_id=$1`, agent); err == nil {
		t.Fatal("schema-13 connection retained write access after migration")
	}
	beforeFence := runtimeFenceSnapshot(t, raw)
	beforeExecution := runtimeExecutionSnapshot(t, raw)
	_, err = raw.Exec(ctx, oldDDL)
	var rejected *pgconn.PgError
	if !errors.As(err, &rejected) || rejected.Code != "55000" || rejected.Message != "unsupported runtime writer protocol" {
		t.Fatal("complete schema-13 startup was not rejected", err)
	}
	if runtimeFenceSnapshot(t, raw) != beforeFence || runtimeExecutionSnapshot(t, raw) != beforeExecution {
		t.Fatal("rejected schema-13 startup changed the writer fence or durable execution")
	}
}
