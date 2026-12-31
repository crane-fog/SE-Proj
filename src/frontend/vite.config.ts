import { defineConfig } from "vite";
import vue from "@vitejs/plugin-vue";

export default defineConfig({
    plugins: [vue()],
    server: {
        port: 5173,
        proxy: {
            "/healthz": "http://127.0.0.1:8989",
            "/api": {
                target: "http://localhost:8989",
                changeOrigin: true,
            },
        },
    },
    build: {
        outDir: "dist",
        emptyOutDir: true,
    },
});
