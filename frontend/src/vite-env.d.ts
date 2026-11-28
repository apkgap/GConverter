/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** Set to "1" to force the test-only mock harness (never set in the shipped build). */
  readonly VITE_FC_MOCK?: string;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
