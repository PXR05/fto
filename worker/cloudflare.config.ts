import { defineConfig } from "cf/config";

export default defineConfig({
  worker: {
    name: "fto-signal",
    entrypoint: "./src/index.mjs",
    compatibilityDate: "2026-12-27",
    observability: {
      enabled: true,
      traces: {
        enabled: true,
      },
    },
    routes: [
      {
        pattern: "signal.fto.pxr0.dev",
        customDomain: true,
      },
    ],
    env: {
      SIGNAL_HUB: {
        durableObject: {
          className: "SignalHub",
          storage: "sqlite",
        },
      },
    },
  },
});
