type KatexModule = typeof import("katex").default;

let katexInstance: KatexModule | null = null;
let katexPromise: Promise<KatexModule> | null = null;

export function getLoadedKatex(): KatexModule | null {
  return katexInstance;
}

export function loadKatex(): Promise<KatexModule> {
  if (katexInstance) return Promise.resolve(katexInstance);
  if (!katexPromise) {
    katexPromise = Promise.all([
      import("katex"),
      import("katex/dist/katex.min.css"),
    ])
      .then(([mod]) => {
        katexInstance = mod.default;
        return mod.default;
      })
      .catch((error) => {
        katexPromise = null;
        throw error;
      });
  }
  return katexPromise;
}

export function _resetKatexLoaderForTest() {
  katexInstance = null;
  katexPromise = null;
}
