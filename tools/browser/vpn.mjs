import assert from "node:assert/strict";
import {randomUUID} from "node:crypto";
import {setTimeout as sleep} from "node:timers/promises";
import {chromium} from "playwright";
import {button, run, session, shutdown, startCask} from "./transfer-setup.mjs";
import {choose} from "./select.mjs";

const base="http://127.0.0.1:8080";
const api=base+"/api/v1/vpn";
const key=Buffer.alloc(32,1).toString("base64");
const profile=`[Interface]
Address = 10.2.0.2/32
PrivateKey = ${key}
[Peer]
AllowedIPs = 0.0.0.0/0
Endpoint = 198.51.100.4:51820
PublicKey = ${key}
`;
async function headers(page) {
  const {token}=await (await page.request.get(base+"/api/auth/token")).json();
  return {Authorization:"Bearer "+token};
}
async function worker(active) {
  for(let i=0;i<32;i++){
    const res=await fetch("http://127.0.0.1:8091/v1/torrents/",{signal:AbortSignal.timeout(500)}).catch(()=>null);
    if(active ? res?.status===401 : !res)return;
    await sleep(250);
  }
  throw Error(active?"Worker failed to start":"Worker failed to stop");
}

let browser;
try {
  process.env.CASK_VPN_MANAGED="true";
  process.env.CASK_VPN_TOKEN=randomUUID();
  run("node",["arr-fixture.mjs"]);
  // No tunnel executable or internet is available in this fixture.
  const gateway=run("/gateway",[]);
  run("/peer-guard",[],{CASK_PEER_MODE:"direct"});
  await startCask(4);
  browser=await chromium.launch({executablePath:"/usr/bin/chromium"});
  const owner=await session(browser,true);
  const member=await session(browser,false);
  const memberAuth=await headers(member);
  assert.equal((await member.request.get(api,{headers:memberAuth})).status(),403);
  assert.equal((await member.request.put(api,{headers:memberAuth,data:{profile}})).status(),403);
  const auth=await headers(owner);
  for(const data of [{profile},{password:key,revision:"oops"},'{"password":"'+key+'"']){
    const res=await owner.request.put(api,{headers:{...auth,"Content-Type":"application/json"},data});
    assert.equal(res.status(),400);
    assert.ok(!(await res.text()).includes(key));
  }
  await owner.bringToFront();
  await owner.goto(base+"/#vpn");
  await owner.reload();
  const select=name=>owner.getByRole("combobox",{name,exact:true});
  const save=async()=>{
    const result=owner.waitForResponse(r=>r.url()===api&&r.request().method()==="PUT");
    await button(owner,"Save VPN settings").click();
    const response=await result;
    assert.ok(!(await response.text()).includes(key));
    return response.status();
  };
  await owner.locator('#vpn-regions option[value="Netherlands"]').waitFor({state:"attached"});
  const region=owner.getByLabel("Region",{exact:true});
  await region.fill("Netherlands");
  await owner.getByLabel("VPN username").fill("fixture");
  await owner.getByLabel("VPN password").fill(key);
  await button(owner,"Protect all four routes").click();
  for(const label of [/Indexers/,/Torrent RSS/,/TMDB/]){
    assert.ok(await owner.getByRole("checkbox",{name:label}).isChecked());
  }
  assert.equal(await save(),200);
  await owner.getByText("Protection unavailable",{exact:true}).waitFor();
  assert.equal(await owner.locator(".vpn-facts strong").filter({hasText:/^Blocked$/}).count(),4);
  await worker(false);
  await choose(select("VPN protocol"),"openvpn");
  assert.equal(await region.inputValue(),"Netherlands");
  assert.equal(await owner.getByLabel("VPN password").inputValue(),"");
  await choose(select("VPN provider"),"protonvpn");
  await owner.locator('#vpn-countries option[value="Netherlands"]').waitFor({state:"attached"});
  assert.equal(await region.count(),0);
  await owner.getByRole("checkbox",{name:/Torrent RSS/}).uncheck();
  await owner.getByRole("checkbox",{name:/TMDB/}).uncheck();
  await choose(select("VPN provider"),"expressvpn");
  await owner.getByLabel("VPN username").waitFor();
  await choose(select("VPN provider"),"custom");
  await choose(select("VPN protocol"),"openvpn");
  await owner.getByLabel("VPN profile").fill("up /tmp/script");
  assert.equal(await save(),422);
  await owner.getByRole("alert").filter({hasText:"Unsupported OpenVPN directive"}).waitFor();
  // Importing a .conf switches protocols automatically.
  await owner.locator('input[type="file"]').setInputFiles({name:"provider.conf",mimeType:"text/plain",buffer:Buffer.from(profile)});
  await choose(select("Cask Torrent route"),"vpn");
  await owner.getByRole("checkbox",{name:/Indexers/}).check();
  assert.equal(await save(),200);
  await owner.getByText(/Settings saved/).waitFor();
  await owner.getByText("Protection unavailable",{exact:true}).waitFor();
  assert.ok(await button(owner,"Test kill switch").isDisabled());
  assert.equal(await owner.getByLabel("VPN profile").count(),0);
  assert.ok(await owner.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  const settings=await owner.request.get(api,{headers:auth});
  assert.ok(!(await settings.text()).includes(key));
  const current=await settings.json();
  assert.deepEqual(current.routes,{torrents:"vpn",sources:true,feeds:false,metadata:false});
  assert.equal(current.provider,"custom");
  assert.equal(current.locations,undefined);
  assert.equal(current.protocol,"wireguard");
  await worker(false);
  await choose(select("Cask Torrent route"),"direct");
  const consent=owner.getByRole("checkbox",{name:/peers can see/});
  assert.ok(await consent.evaluate(el=>!el.checkValidity()));
  await consent.check();
  assert.equal(await save(),200);
  await worker(true);
  await choose(select("Cask Torrent route"),"vpn");
  assert.equal(await save(),200);
  await worker(false);
  await choose(select("Cask Torrent route"),"direct");
  await consent.check();
  assert.equal(await save(),200);
  await worker(true);
  gateway.kill();
  await worker(false);
  console.log("PASS: custom provider, redaction, member permissions and torrent suspension");
}finally{
  await browser?.close();
  shutdown();
}
