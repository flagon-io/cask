import assert from "node:assert/strict";
import { mkdir, copyFile, constants, readFile } from "node:fs/promises";

export async function seedMatches() {
  const root = process.env.CASK_LIBRARY_DIR;
  const show = root + "/tv/Fixture Library Series (2024)";
  await mkdir(show, { recursive: true });
  await mkdir(root + "/movies", { recursive: true });
  for (const path of [
    show + "/Pilot.S01E01.mkv",
    root + "/movies/Archive.Feature (1997).mkv",
  ]) {
    await copyFile(
      process.env.CASK_DOWNLOAD_DIR + "/fixture.mkv",
      path,
      constants.COPYFILE_EXCL,
    );
  }
}

export async function matchTitles(page) {
  await page.setViewportSize({ width: 360, height: 740 });
  await page.getByRole("button", { name: "Library", exact: true }).click();
  await page.getByRole("button", { name: "Match local titles" }).click();
  const panel = page.locator(".match-panel");
  const action = (name) => panel.getByRole("button", { name, exact: true });
  await action("Find suggestions").click();
  await action("Review (2)").waitFor();
  assert.ok(
    await panel.evaluate((el) => el.scrollWidth <= el.clientWidth),
    "mobile match list fits",
  );
  await action("Review (2)").click();
  await panel.getByText(/TMDB 9001/).waitFor();
  await panel.getByText(/TMDB 2001/).waitFor();
  if (process.env.CASK_BROWSER_SCREENSHOT)
    await page.screenshot({
      path: process.env.CASK_BROWSER_SCREENSHOT + "-match.png",
    });
  await action("Save changes").click();
  await panel.getByText("2 titles updated.").waitFor();
  await action("Linked").click();
  await panel.getByRole("button", { name: /Archive.Feature/ }).click();
  await panel.getByLabel("Search TMDB by title or #ID").fill("#9001");
  await panel.getByText("TMDB 9001 · Current").waitFor();
  await action("Remove match").click();
  await action("Review (1)").click();
  await action("Save changes").click();
  await panel.getByText("1 title updated.").waitFor();
  await action("Done").click();
  assert.equal(
    await readFile(
      process.env.CASK_LIBRARY_DIR + "/movies/Archive.Feature (1997).mkv",
      "utf8",
    ),
    "fixture",
  );
  console.log(
    "PASS: reviewed movie and series matching, direct TMDB lookup, unlink and original file preservation",
  );
}
