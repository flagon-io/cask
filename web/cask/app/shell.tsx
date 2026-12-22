"use client";
import {useRef,useState} from "react";
import {PlexButton} from "./plex-button";

import { CalendarDays,Activity, Bell, Compass, Film, Clapperboard, ListVideo, LogOut, Settings2, SlidersHorizontal, Plug, ShieldCheck, WandSparkles, ArrowUpRight, ChevronRight, Download, type LucideIcon } from "lucide-react";

export type View = "discover"|"library"|"wanted"|"requests"|"activity"|"settings"|"connections"|"acquisition"|"permissions"|"automation"|"notifications"|"setup";
const primary: {id:View;label:string;icon:LucideIcon}[] = [
  {id:"discover",label:"Discover",icon:Compass},
  {id:"library",label:"Library",icon:Film},
  {id:"requests",label:"Requests",icon:ListVideo},
  {id:"wanted",label:"Wanted",icon:CalendarDays},
  {id:"activity",label:"Activity",icon:Activity},
];
export const settingsItems: {id:View;label:string;description:string;icon:LucideIcon}[] = [
  {id:"setup",label:"Setup",description:"Metadata and initial configuration",icon:WandSparkles},
  {id:"connections",label:"Media connections",description:"Playback servers and existing media managers",icon:Plug},
  {id:"acquisition",label:"Sources & clients",description:"External download clients and search sources",icon:Download},
  {id:"permissions",label:"Permissions",description:"Request approvals and account access",icon:ShieldCheck},
  {id:"automation",label:"Automation",description:"Fulfillment preferences and optional delegation",icon:SlidersHorizontal},
  {id:"notifications",label:"Notifications",description:"Events and delivery destinations",icon:Bell},
];
export const isSettings = (view:View) => view==="settings"||settingsItems.some(item=>item.id===view);

export function Brand() {
  return <div className="brand"><span className="brand-symbol" aria-hidden="true"><Clapperboard size={21} strokeWidth={2.3}/></span>Cask</div>;
}

export function Sidebar({view,admin,email,onNavigate,onSignOut}:{view:View;admin:boolean;email:string;onNavigate:(v:View)=>void;onSignOut:()=>void}) {
  const account=useRef<HTMLDialogElement>(null);
  const [open,setOpen]=useState(false);
  const nav=(id:View,label:string,Icon:LucideIcon,current:boolean)=>(
    <button key={id} type="button" className={`nav-item ${current?"current":""}`} aria-current={view===id?"page":undefined} onClick={()=>onNavigate(id)}><Icon size={19} aria-hidden="true"/><span>{label}</span></button>
  );
  return <aside className="sidebar">
    <button className="brand-link" aria-label="Cask home" onClick={()=>onNavigate("discover")}><Brand/></button>
    <nav className="sidebar-nav" aria-label="Main navigation">
      {primary.filter(item=>(item.id!=="activity"&&item.id!=="wanted")||admin).map(item=>nav(item.id,item.label,item.icon,view===item.id))}
      {admin&&<div className="settings-nav">
        {nav("settings","Settings",Settings2,isSettings(view))}
        {isSettings(view)&&view!=="settings"&&<div className="settings-subnav" aria-label="Settings navigation">{settingsItems.map(item=>nav(item.id,item.label,item.icon,view===item.id))}</div>}
      </div>}
    </nav>
    <div className="sidebar-account">
      <button type="button" className="account-avatar" aria-label="Account settings" title="Account settings" onClick={()=>{setOpen(true);account.current?.showModal()}}>{email[0]?.toUpperCase()??"C"}</button>
      <dialog ref={account} className="title-dialog account-dialog" onClose={()=>setOpen(false)} aria-labelledby="account-title">
        <div className="dialog-top"><h2 id="account-title">Account</h2><button className="secondary" type="button" onClick={()=>account.current?.close()}>Close</button></div>
        <p>{email}</p><p className="muted">Link your own Plex identity to sign in to this account. Your Cask permissions stay the same.</p>
        {open&&<PlexButton purpose="link"/>}
      </dialog>
      <div className="account-info"><p className="account-email" title={email}>{email}</p><small>{admin?"Administrator":"Member"}</small></div>
      <button className="icon-button" aria-label="Sign out" title="Sign out" onClick={onSignOut}><LogOut size={18}/></button>
    </div>
  </aside>;
}

export function SettingsHome({onNavigate}:{onNavigate:(v:View)=>void}) {
  return <main className="library">
    <div className="heading-row"><div><h1>Settings</h1><p className="muted">Manage your Cask installation.</p></div></div>
    <div className="settings-grid">
      {settingsItems.map(({id,label,description,icon:Icon})=><button key={id} className="settings-tile surface" onClick={()=>onNavigate(id)}><span className="settings-icon"><Icon size={22}/></span><span><strong>{label}</strong><small>{description}</small></span><ChevronRight className="tile-arrow" size={18}/></button>)}
    </div>
    <section className="surface settings-developer">
      <div><h2>Developer resources</h2><p className="muted">API documentation and source code.</p></div>
      <div className="actions"><a className="secondary link-button" href="/api/v1/docs" target="_blank" rel="noreferrer">API reference <ArrowUpRight size={15}/></a><a className="secondary link-button" href="https://github.com/flagon-io/cask" target="_blank" rel="noreferrer">GitHub <ArrowUpRight size={15}/></a></div>
    </section>
  </main>;
}
