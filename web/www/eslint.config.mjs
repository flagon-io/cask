import { defineConfig, globalIgnores } from "eslint/config";
import next from "@next/eslint-plugin-next";
import typescript from "typescript-eslint";

export default defineConfig([
  globalIgnores([".next/**", "next-env.d.ts"]),
  ...typescript.configs.recommended,
  { files: ["src/**/*.{ts,tsx}"], ...next.configs["core-web-vitals"] },
]);
