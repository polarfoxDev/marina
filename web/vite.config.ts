import { defineConfig, loadEnv } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import pkg from "./package.json" with { type: "json" };

// https://vitejs.dev/config/
export default defineConfig(({ mode }) => ({
  plugins: [react(), tailwindcss()],
  // package.json's version always equals the repo's VERSION file (enforced
  // by internal/version/version_test.go), so the UI shows the app version.
  // CI builds of develop set APP_VERSION (e.g. 1.0.0-next.abc1234) instead.
  define: {
    __APP_VERSION__: JSON.stringify(
      loadEnv(mode, ".", "APP_").APP_VERSION || pkg.version,
    ),
  },
  server: {
    proxy: {
      "/api": {
        target: "http://localhost:8080",
        changeOrigin: true,
      },
    },
  },
  build: {
    outDir: "dist",
    assetsDir: "assets",
  },
}));
