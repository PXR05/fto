import { bindings, defineConfig, exports } from "cf/config";

export default defineConfig({
  worker: {
    name: "fto-signal",
    entrypoint: "./src/index.ts",
    compatibilityDate: "2026-12-27",
    observability: {
      enabled: true,
      traces: {
        enabled: true,
      },
    },
    domains: ["signal.fto.pxr0.dev"],
    env: {
      SIGNAL_HUB: bindings.durableObject({
        worker: "fto-signal",
        exportName: "SignalHub",
      }),
    },
    exports: {
      SignalHub: exports.durableObject({ storage: "sqlite" }),
    },
  },
});
