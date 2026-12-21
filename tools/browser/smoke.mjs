import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { chromium } from "playwright";

const { email, password } = JSON.parse(await readFile(process.env.CASK_SMOKE_STATE_FILE, "utf8"));
const base = process.env.CASK_SMOKE_URL ?? "http://127.0.0.1:8080";
const fixture = process.env.CASK_FIXTURE_BASE ?? "http://arr-fixture:7878";
const browser = await chromium.launch({ headless: true, executablePath: process.env.CASK_BROWSER_EXECUTABLE || undefined });
const page = await browser.newPage({ viewport: { width: 1440, height: 900 } });
const errors = [];
page.on("pageerror", error => errors.push(error.message));

try {
  await page.goto(base);
  await page.getByLabel("Email", { exact: true }).fill(email);
  await page.getByLabel("Password", { exact: true }).fill(password);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await page.getByRole("heading", { name: "Library", exact: true }).waitFor();
  await page.getByRole("cell", { name: /Fixture Movie/ }).waitFor();
  if (process.env.CASK_BROWSER_SCREENSHOT) await page.screenshot({path:process.env.CASK_BROWSER_SCREENSHOT+"-desktop.png",fullPage:true});
  await page.getByRole("button", { name: "Movies", exact: true }).click();
  await page.getByText("2 matching", { exact: true }).waitFor();
  await page.getByRole("textbox", { name: "Search titles" }).fill("Missing");
  await page.getByRole("button", { name: "Search", exact: true }).click();
  await page.getByText("1 matching", { exact: true }).waitFor();
  await page.getByRole("cell", { name: /Fixture Missing/ }).waitFor();
  await page.getByRole("button", { name: "Connections", exact: true }).click();
  await page.getByRole("heading", { name: "Connections", exact: true }).waitFor();
  await page.getByRole("button", { name: "Add connection", exact: true }).click();
  await page.getByLabel("Name", { exact: true }).fill("Browser fixture");
  await page.getByLabel("Base URL", { exact: true }).fill(fixture + "/radarr");
  await page.getByLabel("API key", { exact: true }).fill("fixture-only-not-a-real-secret");
  await page.getByRole("button", { name: "Test connection", exact: true }).click();
  await page.getByText(/Connected successfully/).waitFor();
  await page.getByRole("button", { name: "Save connection", exact: true }).click();
  const card = page.locator("article", { has: page.getByRole("heading", { name: "Browser fixture", exact: true }) });
  await card.waitFor();
  assert.ok(!(await card.innerText()).includes("fixture-only-not-a-real-secret"));
  await card.getByRole("button", { name: "Edit", exact: true }).click();
  assert.equal(await page.getByLabel("API key", { exact: true }).inputValue(), "");
  await page.getByLabel("Name", { exact: true }).fill("Browser renamed");
  await page.getByRole("button", { name: "Save changes", exact: true }).click();
  const renamed = page.locator("article", { has: page.getByRole("heading", { name: "Browser renamed", exact: true }) });
  await renamed.waitFor();
  await renamed.getByRole("button", { name: "Remove", exact: true }).click();
  await renamed.getByRole("button", { name: "Remove", exact: true }).click();
  await renamed.waitFor({ state: "detached" });
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole("button", { name: "Library", exact: true }).click();
  await page.getByRole("heading", { name: "Library", exact: true }).waitFor();
  assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth));
  if (process.env.CASK_BROWSER_SCREENSHOT) await page.screenshot({path:process.env.CASK_BROWSER_SCREENSHOT+"-mobile.png",fullPage:true});
  assert.equal(errors.length, 0, errors.join("\n"));
  console.log("PASS: browser login, inventory search, connection test/save/edit/remove and mobile layout");
} finally {
  await browser.close();
}
