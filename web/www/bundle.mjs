import { cp } from "node:fs/promises";

// Next's standalone server expects these alongside its traced files.
for (const path of ["public", ".next/static"]) {
  await cp(path, ".next/standalone/" + path, { recursive: true });
}
