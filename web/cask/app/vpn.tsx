"use client";

import { useEffect, useRef, useState } from "react";
import { ShieldCheck, ShieldAlert } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { SelectField, SelectItem } from "@/components/ui/select";
import { authenticatedApiClient } from "@/lib/api-client";
import type { components } from "@/lib/generated/api";
import "./vpn.css";

type Status = components["schemas"]["VPNStatus"];
type Draft = components["schemas"]["VPNSave"];
type Protocol = Draft["protocol"];
const labels = {setup:"Choose a provider",connecting:"Connecting",connected:"Connected",blocked:"Protection unavailable",testing:"Testing the firewall",external:"Managed outside Cask"};
const choices = [
  ["sources","Indexers","Torznab and Newznab searches, feeds and release files"],
  ["feeds","Torrent RSS","Direct torrent feeds and their enclosures"],
  ["metadata","TMDB","Server requests for movie and series metadata"],
] as const;

function routeLabel(protectedRoute: boolean, status: Status, offline: boolean) {
  if (offline) return "Unknown";
  if (!status.revision) return "Paused";
  if (!protectedRoute) return "Direct";
  return status.state === "connected" ? "VPN route active" : "Blocked";
}

function edit(current: Status): Draft {
  const {revision,provider,protocol,country,region,server,routes}=current;
  return {revision,provider,protocol,country,region,server,routes,replace:revision===0};
}

function External() {
  return <section className="surface editor">
    <h2>Enable the managed gateway</h2>
    <p>This installation uses deployment settings. Cask cannot check an external tunnel from here.</p>
    <ol>
      <li>Follow the <a href="https://github.com/flagon-io/cask/blob/main/docs/vpn.md" target="_blank" rel="noreferrer">VPN setup guide</a> to prepare the torrent folders and gateway token.</li>
      <li>Stop the previous torrent service. Use the managed Compose file in place of the static VPN and torrent files.</li>
      <li>Return here to choose a provider or import a custom profile.</li>
    </ol>
    <code>docker compose -f compose.yml -f compose.vpn-managed.yml up -d --build</code>
  </section>;
}

export default function VPN() {
  const [status,setStatus]=useState<Status>();
  const [locations,setLocations]=useState<Status["locations"]>();
  const [form,setForm]=useState<Draft>();
  const [busy,setBusy]=useState(false);
  const [error,warn]=useState("");
  const [offline,setOffline]=useState(false);
  const [saved,setSaved]=useState(false);
  const version=useRef(0);
  useEffect(()=>{
    const controller=new AbortController();
    const {signal}=controller;
    let timer:ReturnType<typeof setTimeout>;
    let wantLocations=true;
    async function read(){
      const before=version.current;
      try {
        if(document.hidden)return;
        const api=await authenticatedApiClient();
        const {data}=await api.GET("/api/v1/vpn",{cache:"no-store",signal,params:{query:wantLocations?{locations:true}:{}}});
        if(!data)throw Error();
        if(!signal.aborted && version.current===before){
          setStatus(data);
          if(wantLocations){setLocations(data.locations);wantLocations=false;}
          setForm(old=>old??edit(data));
          setOffline(false);
        }
      }catch{
        if(!signal.aborted && version.current===before)setOffline(true);
      }finally{
        if(!signal.aborted)timer=setTimeout(read,5000);
      }
    }
    void read();
    return ()=>{controller.abort();clearTimeout(timer);};
  },[]);
  async function submit(action:"save"|"test"|"reconnect"){
    if(!form||busy)return;
    version.current++;
    setBusy(true);warn("");setSaved(false);
    try{
      const api=await authenticatedApiClient();
      const result=action==="save"
        ? await api.PUT("/api/v1/vpn",{body:form})
        : await api.POST("/api/v1/vpn/check",{body:{action,revision:form.revision}});
      if(!result.data){warn(result.error?.detail??"Could not apply VPN settings.");return;}
      setStatus(result.data);
      if(action==="save"){setForm(edit(result.data));setSaved(true);}
    }catch{warn("Gateway unavailable. Check its connection and reload before retrying.");}
    finally{version.current++;setBusy(false);}
  }
  const provider=status?.providers?.find(p=>p.id===form?.provider);
  const wg=form?.protocol==="wireguard";
  const pia=provider?.id==="pia"&&wg;
  const custom=provider?.id==="custom";
  const hints=locations?.find(g=>g.provider===form?.provider && g.protocol===form?.protocol);
  const isPIA=provider?.id==="pia";
  const login=!wg||pia;
  const stale=status?.revision!==form?.revision;
  function change(patch:Partial<Draft>){
    setForm(old=>old?{...old,...patch}:old);setSaved(false);warn("");
  }
  function select(id:string,protocol?:Protocol){
    if(!form)return;
    const target=status?.providers?.find(p=>p.id===id);
    setForm({revision:form.revision,routes:form.routes,provider:id,region:id==="pia"&&form.provider===id?form.region:undefined,protocol:protocol??(target?.wireguard?"wireguard":"openvpn"),replace:true});
    setSaved(false);warn("");
  }
  async function readFile(file:File | undefined){
    if(!file)return;
    if(file.size>65536){warn("Select a file up to 64 KiB.");return;}
    setBusy(true);
    try{
      const profile=await file.text();
      profileText(profile);
    }catch{warn("Unable to read this file.");}finally{setBusy(false);}
  }
  function profileText(profile:string) {
    const protocol=/^\s*\[interface\]/im.test(profile)?"wireguard":/^\s*client\s*$/im.test(profile)?"openvpn":form?.protocol;
    change({profile,protocol,...(protocol!==form?.protocol?{username:undefined,password:undefined}:{})});
  }
  const connected=!offline && status?.state==="connected";
  const Icon=connected?ShieldCheck:ShieldAlert;
  return <main className="library vpn-page">
    <div className="heading-row"><div><h1>VPN &amp; routing</h1><p className="muted">Choose how Cask reaches peers and internet services.</p></div></div>
    {offline && <p className="notice error" role="alert">Gateway status unavailable. Retrying automatically.</p>}
    {!status&&!offline&&<p role="status">Checking gateway…</p>}
    {status&&!status.managed&&<External/>}
    {status?.managed&&form&&<>
      <section className="surface vpn-health" aria-label="Connection status">
        <div className="vpn-line"><Icon size={22} aria-hidden/><strong role="status">{offline?"Unknown":labels[status.state]}</strong>
          {status.revision>0&&<span>{status.providers?.find(p=>p.id===status.provider)?.label} · {status.protocol==="wireguard"?"WireGuard":"OpenVPN"}</span>}
        </div>
        <div className="vpn-facts">
          <div><small>Verified exit IP</small><strong>{connected?status.exit_ip:"Unavailable"}</strong></div>
          <div><small>Direct connection test</small><strong>{offline?"Unknown":status.kill_switch==="blocked"?"Blocked by firewall":status.kill_switch==="exposed"?"Direct connection succeeded":status.kill_switch==="inconclusive"?"Inconclusive":"Awaiting test"}</strong></div>
          <div><small>Cask Torrent</small><strong>{offline?"Unknown":status.routes.torrents==="paused"?"Paused":routeLabel(status.routes.torrents==="vpn",status,offline)}</strong></div>
          {choices.map(([key,name])=><div key={key}><small>{name}</small><strong>{routeLabel(status.routes[key],status,offline)}</strong></div>)}
        </div>
        {!offline&&status.message&&<p>{status.message}</p>}
        {status.checked&&<small>Last check {new Date(status.checked).toLocaleString()}</small>}
        {status.revision>0&&<div className="actions">
          <Button variant="secondary" disabled={!connected||busy||stale} onClick={()=>void submit("test")}>Test kill switch</Button>
          <Button variant="secondary" disabled={busy||stale||offline} onClick={()=>void submit("reconnect")}>Reconnect</Button>
        </div>}
        <small>Checks use ipify over the tunnel. The firewall test also tries a direct TCP connection without sending data. Testing and reconnecting can interrupt protected playback.</small>
      </section>
      <form autoComplete="off" onSubmit={e=>{e.preventDefault();void submit("save");}}>
        <fieldset disabled={busy||offline||stale} className="vpn-fields">
          <section className="surface editor">
            <h2>Connection</h2>
            <Label>Provider<SelectField aria-label="VPN provider" value={form.provider} onValueChange={v=>select(String(v))}>
              {status.providers?.map(p=><SelectItem key={p.id} value={p.id}>{p.label}</SelectItem>)}
            </SelectField></Label>
            <Label>Protocol<SelectField aria-label="VPN protocol" value={form.protocol} onValueChange={v=>select(form.provider,v as Protocol)}>
              {provider?.wireguard&&<SelectItem value="wireguard">WireGuard</SelectItem>}
              {provider?.openvpn&&<SelectItem value="openvpn">OpenVPN</SelectItem>}
            </SelectField></Label>
            {!custom&&<small>Choose Custom provider to use an exported configuration from any compatible service.</small>}
            {pia&&<p className="muted">Cask registers a new WireGuard key with PIA when the gateway connects. Registration contacts PIA before the tunnel starts.</p>}
            {!custom&&<>
              {!pia&&(!hints || !!hints.countries?.length || !!form.country)&&<Label>Country<Input list="vpn-countries" placeholder="Any country" value={form.country??""} onChange={e=>change({country:e.target.value})}/></Label>}
              {(!hints || isPIA || !!hints.regions?.length || !!form.region)&&<Label>Region<Input list="vpn-regions" placeholder={pia?"Netherlands":"Any region"} required={pia} value={form.region??""} onChange={e=>change({region:e.target.value})}/></Label>}
              <datalist id="vpn-countries">{hints?.countries?.map(v=><option key={v} value={v}/>)}</datalist>
              <datalist id="vpn-regions">{hints?.regions?.map(v=><option key={v} value={v}/>)}</datalist>
              {!pia&&<Label>Server hostname<Input placeholder="Automatic" value={form.server??""} onChange={e=>change({server:e.target.value})}/></Label>}
              <small>{pia?"Enter one PIA region name or ID. WireGuard availability is checked with PIA when connecting.":"Leave location filters blank for automatic selection."} {hints&&"Suggestions come from the bundled server list. You can also type a location."}</small>
            </>}
            {status.revision>0&&form.provider===status.provider&&form.protocol===status.protocol&&
              <label className="monitor-check"><input type="checkbox" checked={!!form.replace} onChange={e=>change({replace:e.target.checked,username:undefined,password:undefined,address:undefined,private_key:undefined,preshared_key:undefined,profile:undefined})}/>Replace saved credentials</label>}
            {form.replace&&<>
              {custom&&<>
                <Label>Import WireGuard (.conf) or OpenVPN (.ovpn)
                  <input type="file" key={form.protocol} accept=".conf,.ovpn" onChange={e=>void readFile(e.target.files?.[0])}/>
                </Label>
                <Label>Or paste profile<textarea aria-label="VPN profile" required spellCheck={false} value={form.profile??""} onChange={e=>profileText(e.target.value)} rows={5}/></Label>
                <small>{wg?"Use one peer and a full IPv4 tunnel. Gateway DNS replaces profile DNS.":"Use one remote with an inline CA and server certificate verification. Supply login details below if required."} Scripts and external files are unsupported.</small>
              </>}
              {login?<><Label>VPN username<Input required={!custom} value={form.username??""} onChange={e=>change({username:e.target.value})}/></Label>
                <Label>VPN password<Input type="password" autoComplete="new-password" required={!custom} value={form.password??""} onChange={e=>change({password:e.target.value})}/></Label>
                <small>{pia?"Use your PIA account username and password.":isPIA?"Use your PIA OpenVPN credentials.":"Use the manual OpenVPN credentials issued by your provider."}</small></>:
                !custom&&<>
                  <Label>WireGuard private key<Input required autoComplete="new-password" type="password" value={form.private_key??""} onChange={e=>change({private_key:e.target.value})}/></Label>
                  <Label>Tunnel IPv4 address<Input placeholder={["protonvpn","nordvpn"].includes(form.provider)?"Automatic":"10.0.0.2/32"} required={!["protonvpn","nordvpn"].includes(form.provider)} value={form.address??""} onChange={e=>change({address:e.target.value})}/></Label>
                  <Label>Preshared key {form.provider==="airvpn"?"(required)":"(optional)"}<Input type="password" autoComplete="new-password" required={form.provider==="airvpn"} value={form.preshared_key??""} onChange={e=>change({preshared_key:e.target.value})}/></Label>
                </>}
              <small>Credentials and imported profiles are stored in the gateway’s private volume. Saved secrets cannot be viewed here.</small>
            </>}
          </section>
          <section className="surface editor">
            <h2>Traffic</h2>
            <Label>Cask Torrent<SelectField aria-label="Cask Torrent route" value={form.routes.torrents} onValueChange={v=>change({routes:{...form.routes,torrents:v as Draft["routes"]["torrents"]},confirm_direct:false})}>
              <SelectItem value="vpn">Require VPN</SelectItem>
              <SelectItem value="paused">Pause all peer traffic</SelectItem>
              <SelectItem value="direct">Direct connection</SelectItem>
            </SelectField></Label>
            {form.routes.torrents==="direct"&&status.routes.torrents!=="direct"&&<label className="monitor-check">
              <input type="checkbox" required checked={!!form.confirm_direct} onChange={e=>change({confirm_direct:e.target.checked})}/>I understand peers can see my public IP address.</label>}
            <h3>Require VPN for</h3>
            <Button type="button" variant="secondary" onClick={()=>change({routes:{torrents:"vpn",sources:true,feeds:true,metadata:true},confirm_direct:false})}>Protect all four routes</Button>
            {choices.map(([key,name,help])=><label className="vpn-choice" key={key}>
              <input type="checkbox" checked={form.routes[key]} onChange={e=>change({routes:{...form.routes,[key]:e.target.checked}})}/>
              <span><strong>{name}</strong><small>{help}</small></span>
            </label>)}
            <p className="muted">Unchecked services connect directly. Protected requests stop if the tunnel fails. Cask Torrent resumes retained downloads when protection returns.</p>
            <small>Configure external clients, tracker proxies, browser solvers and IRC separately. These settings cover Cask’s own connections.</small>
          </section>
        </fieldset>
        {stale&&<p role="alert">VPN settings changed elsewhere. <Button type="button" variant="secondary" onClick={()=>setForm(edit(status))}>Load current settings</Button></p>}
        {error&&<p role="alert" className="notice error">{error}</p>}
        <div className="actions">
          <Button type="submit" disabled={busy||stale||offline}>{busy?"Applying…":"Save VPN settings"}</Button>
          {saved&&<span role="status">Settings saved. Check connection status above.</span>}
        </div>
      </form>
    </>}
  </main>;
}
