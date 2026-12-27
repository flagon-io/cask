import assert from "node:assert/strict";
import {constants,copyFile,mkdir,readFile,stat} from "node:fs/promises";
import {choose} from "./select.mjs";
import {packRestart} from "./pack-restart.mjs";

// The collection request is still pending. The first SAB job belongs to
// a different movie, so following the wrong history entry must fail.
export async function approvedNZB(page,base,clip,checkImport){
  const complete=process.env.CASK_DOWNLOAD_DIR+"/../usenet/complete/prequel";
  const source=complete+"/unpacked/Fixture.Prequel.1998.1080p.WEB.webm";
  await mkdir(complete+"/unpacked",{recursive:true});
  await copyFile(clip,source,constants.COPYFILE_EXCL);
  const button=name=>page.getByRole("button",{name,exact:true});
  const rule=page.locator(".movie-rule");
  const keep=rule.getByLabel(/Finish waiting imports/);
  async function save(preserve){
    await rule.getByRole("button",{name:"Save changes",exact:true}).click();
    await keep.waitFor();
    assert.equal(await keep.isChecked(),false);
    if(preserve)await keep.check();
    assert.ok(await rule.evaluate(el=>el.scrollWidth<=el.clientWidth+1));
    await rule.getByRole("button",{name:"Confirm",exact:true}).click();
    await rule.getByText("Automatic downloads enabled for new movie approvals.",{exact:true}).waitFor();
  }
  await page.goto(base+"/#automation");
  await page.reload();
  await choose(rule.getByLabel("Search source"),{label:"NZB source"});
  await choose(rule.getByLabel("Download client"),{label:"SAB client"});
  assert.equal(await rule.getByLabel("Min seeders").count(),0);
  assert.ok(await rule.getByLabel("Import completed movies to the library").isChecked());
  await save(false);
  await button("View requests").click();
  const row=page.locator(".request-row").filter({hasText:"Fixture Prequel"});
  await row.getByRole("button",{name:"Approve",exact:true}).click();
  await row.getByText(/Download progress .*37%/).waitFor({timeout:60000});
  await button("Settings").click();
  await page.getByRole("button",{name:/^Automation Fulfillment/}).click();
  await rule.locator("summary").filter({hasText:"Filename template"}).click();
  const filename=rule.getByLabel("Filename without extension");
  assert.equal(await filename.inputValue(),"{title} [{year}]");
  await filename.fill("{title} ({year})");
  await save(true);
  await button("View requests").click();
  await row.getByText(/Download progress .*37%/).waitFor();
  const verify=await packRestart(page,base)?.duringNZB(row);
  await row.getByText("Imported",{exact:true}).waitFor({timeout:80000});
  verify?.();
  if(verify)console.log("PASS: approved movie recovered after restart without a second NZB search or submission");
  const prefix="/movies/Fixture Prequel (1998) {tmdb-4010}/Fixture Prequel ";
  await checkImport(source,prefix+"[1998].webm",await readFile(clip));
  await assert.rejects(stat(process.env.CASK_LIBRARY_DIR+prefix+"(1998).webm"),{code:"ENOENT"});
  await row.getByRole("button",{name:"Playback",exact:true}).click();
  await button("Watch in Cask").click();
  const player=page.getByRole("dialog",{name:"Playing Fixture Prequel"});
  await player.locator("video").waitFor();
  await page.waitForFunction(()=>document.querySelector("video")?.currentTime>0);
  await button("Close player").click();
  await button("Close playback options").click();
  console.log("PASS: approved collection movie followed its own SAB job, kept its original filename across a rule edit and played from Requests");
}
