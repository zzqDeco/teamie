export type BundleChunkInfo = {
  type: "chunk" | "asset";
  fileName: string;
  name?: string;
  isEntry?: boolean;
  imports?: readonly string[];
  viteMetadata?: {
    importedCss?: Iterable<string>;
  };
};

const CORE_SHELL_CHUNKS = new Set(["authenticated-app", "auth-views"]);

/**
 * Computes the transitive static-import closure for core shell entry chunks so
 * the service worker precaches everything needed for offline `/app` and
 * `/login` cold boot while keeping heavy lazy chunks (`katex-vendor`,
 * `highlight-languages`, `emoji-catalog`, `global-search`, `model-gateway`,
 * admin/developer views) on-demand Cache-First.
 */
export function collectCorePrecacheAssets(
  bundle: Record<string, BundleChunkInfo>,
  indexHtml = "",
): string[] {
  const visited = new Set<string>();
  const assets = new Set<string>();
  const queue: string[] = [];

  for (const [fileName, entry] of Object.entries(bundle)) {
    if (
      entry.type === "chunk" &&
      (entry.isEntry || (entry.name !== undefined && CORE_SHELL_CHUNKS.has(entry.name)))
    ) {
      queue.push(fileName);
    }
  }

  while (queue.length > 0) {
    const current = queue.pop()!;
    if (visited.has(current)) continue;
    visited.add(current);
    const entry = bundle[current];
    if (!entry) continue;
    if (entry.fileName.endsWith(".js") || entry.fileName.endsWith(".css")) {
      assets.add(`/${entry.fileName.replace(/^\/+/, "")}`);
    }
    if (entry.type === "chunk") {
      for (const imp of entry.imports ?? []) {
        if (!visited.has(imp)) queue.push(imp);
      }
      if (entry.viteMetadata?.importedCss) {
        for (const css of entry.viteMetadata.importedCss) {
          assets.add(`/${css.replace(/^\/+/, "")}`);
        }
      }
    }
  }

  for (const match of indexHtml.matchAll(/(?:src|href)=["'](\/assets\/[^"']+\.(?:js|css))["']/g)) {
    assets.add(match[1]);
  }

  return [...assets].sort();
}
