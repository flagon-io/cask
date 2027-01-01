// Optional offline Docker target. Measure a play click through the ended event.
import {chromium} from "playwright";
import {run,session,shutdown,button} from "./transfer-setup.mjs";
import {setTimeout as delay} from "node:timers/promises";
import assert from "node:assert/strict";
const url="http://127.0.0.1:8080";
let browser;
try {
  run("/opt/cask/entrypoint.sh",[],{CASK_LIBRARY_DIR:"/data/media",CASK_BASE_URL:url,CASK_ALLOW_SIGNUP:"true",CASK_CATALOG_VIEWERS:"*",CASK_PLAYBACK_VIEWERS:"*",CASK_MANAGERS_READ_ONLY:"true",CASK_CLIENTS_READ_ONLY:"true"});
  for(let i=0;i<80;i++){
    if((await fetch(url+"/api/auth/cask/setup").catch(()=>null))?.ok)break;
    await delay(250);
  }
  browser=await chromium.launch({executablePath:"/usr/bin/chromium",args:["--disable-background-timer-throttling","--disable-renderer-backgrounding","--disable-backgrounding-occluded-windows","--autoplay-policy=no-user-gesture-required"]});
  const pages=[await session(browser,true),await session(browser,false)];
  for(const page of pages){
    await page.goto(url+"/#library");await page.reload();
    await page.evaluate(()=>{
      for(const type of ["playing","waiting","ended","error"])document.addEventListener(type,e=>{
        if(e.target.tagName!=="VIDEO"||!window.bench)return;
        const b=window.bench;
        if(type==="playing"){
          if(!b.start)b.start=performance.now()-b.t;
          else if(b.wait){b.stallMs+=performance.now()-b.wait;b.wait=0;}
        }
        if(type==="waiting"&&b.start&&!b.wait){b.stalls++;b.wait=performance.now();}
        if(type==="ended"||type==="error"){
          const quality=e.target.getVideoPlaybackQuality();
          Object.assign(b,{done:type,elapsed:performance.now()-b.t,dropped:quality.droppedVideoFrames,frames:quality.totalVideoFrames,duration:e.target.duration,position:e.target.currentTime,width:e.target.videoWidth});
        }
      },true);
    });
  }
  async function exercise(title,count){
    const group=pages.slice(0,count);
    const encodes=group.map(()=>[]);
    const listeners=group.map((page,i)=>async res=>{
      if(!res.url().includes("stream?segment="))return;
      await res.finished();
      encodes[i].push([res.status(),Math.round(res.request().timing().responseEnd)]);
    });
    await Promise.all(group.map(async(page,i)=>{
      await button(page,title).click();
      await page.getByText(/Server conversion · up to/).waitFor();
      await page.getByLabel("Watch without saving progress").check();
      page.on("response",listeners[i]);
    }));
    await Promise.all(group.map(async(page,i)=>{
      await page.getByRole("button",{name:"Watch in Cask",exact:true}).evaluate(el=>{
        window.bench={t:performance.now(),stalls:0,stallMs:0};el.click();
      });
      await page.waitForFunction(()=>window.bench.done || document.querySelector("dialog.cask-cinema [role=alert]"),null,{timeout:110000}).catch(()=>{});
      const result=await page.evaluate(()=>window.bench);
      const {start,elapsed,stalls,stallMs,dropped,frames,duration,position,width}=result;
      console.log("RESULT",JSON.stringify({title,viewers:count,viewer:i+1,
        startup_ms:Math.round(start),elapsed_ms:Math.round(elapsed),stalls,stall_ms:Math.round(stallMs),
        dropped,frames,duration,position,width,segments:encodes[i]}));
      assert.equal(result.done,"ended");
      assert.ok(start>0 && duration>=47 && position>=47 && width===1280 && frames>0);
      assert.ok(encodes[i].length>=6 && encodes[i].every(([status])=>status===200));
      page.off("response",listeners[i]);
      await button(page,"Close player").click();
      await button(page,"Close details").click();
    }));
  }
  async function seek(title,count) {
    const group=pages.slice(0,count);
    await Promise.all(group.map(async page=>{
      await button(page,title).click();
      await page.getByText(/Server conversion · up to/).waitFor();
      await page.getByLabel("Watch without saving progress").check();
      await button(page,"Watch in Cask").click();
      await page.waitForFunction(()=>document.querySelector("video")?.currentTime>0.25,null,{timeout:30000});
      await page.locator("video").evaluate(v=>v.pause());
    }));
    await Promise.all(group.map(async (page,i)=>{
      const target=41;
      const segment=page.waitForResponse(r=>new URL(r.url()).searchParams.get("segment")==="5",{timeout:30000});
      const ms=await page.locator("video").evaluate((v,at)=>new Promise((resolve,reject)=>{
        for(let n=0;n<v.buffered.length;n++){
          if(v.buffered.start(n)<=at && at<v.buffered.end(n))return reject(Error("Seek destination already buffered"));
        }
        const timer=setTimeout(()=>reject(Error("Timed out awaiting seek frame")),30000);
        const start=performance.now();
        function frame(_,meta){
          if(meta.mediaTime>=at-0.1&&!v.seeking){
            clearTimeout(timer);
            resolve(Math.round(performance.now()-start));
          }else v.requestVideoFrameCallback(frame);
        }
        v.currentTime=at;
        v.requestVideoFrameCallback(frame);
        v.play().catch(reject);
      }),target);
      assert.equal((await segment).status(),200);
      console.log("SEEK",JSON.stringify({title,viewers:count,viewer:i+1,target,seek_ms:ms}));
      await button(page,"Close player").click();
      await button(page,"Close details").click();
    }));
  }
  for(const title of ["HD Benchmark","UHD Benchmark"])for(const n of [1,2]){
    await exercise(title,n);
    await seek(title,n);
  }
} finally {shutdown();await browser?.close();}
