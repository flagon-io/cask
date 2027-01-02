// Validate the two repository checklists without contacting any service.
import assert from "node:assert/strict";
import { createInterface } from "node:readline";
import { execFileSync } from "node:child_process";
import { readFileSync, statSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { resolve, relative, isAbsolute, sep } from "node:path";

const root = fileURLToPath(new URL("../", import.meta.url));
const local = /\]\((?![a-z]+:|#)([^\s)#]+)(?:#[^)]*)?\)/gi;
const names = new Set();

function pathFor(link) {
  const target = resolve(root, "docs", link);
  const file = relative(root, target);
  assert.ok(!file.startsWith(".." + sep) && !isAbsolute(file), "External path " + link);
  assert.ok(statSync(target, { throwIfNoEntry: false })?.isFile(), "Missing evidence " + link);
  names.add(file);
  return file.split(sep).join("/");
}

function document(name) {
  const text = readFileSync(resolve(root, "docs", name), "utf8");
  for (const [,link] of text.matchAll(local)) pathFor(link);
  return text;
}

function table(text, header, columns) {
  const lines = text.split(/\r?\n/);
  const start = lines.findIndex(line => line.startsWith("| " + header + " |"));
  assert.ok(start >= 0 && lines[start+1].startsWith("| ---"), "Missing table " + header);
  const rows = [];
  for (const line of lines.slice(start+2)) {
    if (!line.startsWith("|")) break;
    const cells = line.slice(1,-1).split("|").map(s => s.trim());
    assert.ok(cells.length === columns && cells.every(Boolean), "Malformed row " + cells[0]);
    rows.push(cells);
  }
  assert.ok(rows.length, "Empty table " + header);
  assert.equal(new Set(rows.map(r=>r[0])).size, rows.length, "Duplicate entry in " + header);
  return rows;
}

const audit = document("replacement.md");
const readiness = document("readiness.md");
const workflows = table(audit, "Reference workflow", 6);
const viewing = table(readiness, "Viewer task", 3);
const trials = table(readiness, "Workflow", 3);
const counts = { Full: 0, Partial: 0, Missing: 0 };
const references = new Map();

const examples = new Map();
for (const [name, status, evidence, , example, trial] of workflows) {
  const label = status.replaceAll("**", "");
  assert.ok(Object.hasOwn(counts,label), "Unknown status for " + name);
  counts[label]++;
  const tests = Array.from(evidence.matchAll(local), ([,link])=>pathFor(link))
    .filter(file=>file.endsWith("_test.go") || /^tools\/browser\/.+\.mjs$/.test(file) || file.startsWith("tests/"));
  const match = example.match(/^\[(Test\w+)\]\(([^)]+_test\.go)\)$/);
  assert.ok(match, "Missing named test for " + name);
  const [,test,link] = match;
  const file = pathFor(link);
  assert.ok(file.startsWith("services/") &&
    readFileSync(resolve(root,file),"utf8").split("\n").some(line=>line.startsWith("func "+test+"(")),
    "Missing "+test+" in "+file);
  const key = "github.com/flagon-io/cask/"+file.slice(0,file.lastIndexOf("/"))+"/"+test;
  assert.ok(!examples.has(key), "Duplicate CI example "+test);
  examples.set(key,name);
  references.set(name, [...new Set([file,...tests])]);
  const verified = /^\[Verified\]\([^)]+\)$/.test(trial);
  assert.ok(verified || trial==="Unverified", "Unknown household trial status for "+name);
  assert.ok(label!=="Full" || verified, "Full coverage needs household evidence for "+name);
}
const totals = Object.entries(counts).map(([key,n])=>n+" "+key).join(" · ");
assert.ok(audit.includes("**"+workflows.length+" workflows** · "+totals), "Update the capability audit totals to "+totals);
assert.equal(trials.length, workflows.length, "Update the household trial table for the current workflow count");

if (process.argv.includes("--go-results")) {
  const remaining = new Map(examples);
  for await (const line of createInterface({input:process.stdin, crlfDelay:Infinity})) {
    const event = JSON.parse(line);
    if (event.Action==="pass" && event.Test)
      remaining.delete(event.Package+"/"+event.Test);
  }
  assert.equal(remaining.size,0,"No passing result for "+[...remaining.keys()].join(", "));
  console.log("Confirmed "+examples.size+" named examples in Go test results. Household trials are separate.");
} else if (process.argv.includes("--report")) {
  const sha = execFileSync("git", ["rev-parse","HEAD"], { cwd:root, encoding:"utf8" }).trim();
  const rootURL = "https://github.com/flagon-io/cask/blob/"+sha+"/";
  const base = rootURL+"docs/";
  const clean = text => text.replace(/\[([^\]]+)\]\([^)]+\)/g, "$1");
  console.log("# Cask audit worksheet\n");
  console.log("Base commit `"+sha+"`. Record any local edits, test devices and configuration separately. Omit secrets and private media paths.\n");
  console.log("The [documented scope]("+base+"replacement.md#capability-audit) covers "+workflows.length+" isolated workflows. This worksheet starts with no independent passes. Review each claim against its linked tests, then record what you observed on the [trial setup]("+base+"readiness.md).\n");
  for (const [title,rows] of [["Viewing",viewing],["Automation",trials]]) {
    console.log("## "+title+"\n");
    console.log("| Task | Acceptance check | Result | Evidence and remaining gap |\n| --- | --- | --- | --- |");
    for (const [name,,check] of rows) console.log("| "+clean(name)+" | "+clean(check)+" | Unverified | |");
    console.log();
  }
  console.log("## Test references by documented workflow\n");
  for (const [name,tests] of references) {
    const links = tests.map(file=>"["+file.split("/").at(-1)+"]("+rootURL+file+")");
    console.log("- **"+clean(name)+"** "+(links.join(", ") || "No direct test reference."));
  }
} else {
  console.log("Checked "+workflows.length+" workflow references, "+viewing.length+" viewer tasks and "+names.size+" local files. No runtime tests executed.");
}
