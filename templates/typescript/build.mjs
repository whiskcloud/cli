import { build } from "esbuild";
import { solidPlugin } from "esbuild-plugin-solid";

await Promise.all([
  build({
    entryPoints: ["src/index.ts", "src/migrate.ts"],
    outdir: "dist",
    bundle: true,
    platform: "node",
    format: "esm",
    target: "node22",
    sourcemap: "linked",
    legalComments: "none",
    logLevel: "warning",
    banner: { js: "import { createRequire as whiskCreateRequire } from 'node:module'; const require = whiskCreateRequire(import.meta.url);" },
  }),
  build({
    entryPoints: { app: "web/app.tsx" },
    outdir: "dist/public",
    bundle: true,
    platform: "browser",
    format: "esm",
    target: "es2022",
    minify: true,
    sourcemap: "linked",
    legalComments: "none",
    logLevel: "warning",
    plugins: [solidPlugin()],
  }),
]);
