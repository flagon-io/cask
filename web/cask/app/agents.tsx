import { BellRing, Mail, Hash, Smartphone, Webhook } from "lucide-react";
import { siDiscord, siNtfy, siPushbullet, siTelegram } from "simple-icons";
import type { components } from "@/lib/generated/api";

export type Provider = NonNullable<components["schemas"]["DestinationConfig"]["provider"]>;
type Agent = {
  name: string;
  label: string;
  recipient?: string;
  hint: string;
  path?: string;
  color: string;
};

export const agents: Record<Provider, Agent> = {
  gotify: { name:"Gotify", label:"Application token", hint:"Create an application on your Gotify server and paste its token. Request updates use priority 5.", color:"#87caff" },
  webhook: { name:"Webhook", label:"Bearer token", hint:"Receive CloudEvents 1.0 as JSON with event headers. Configure the same bearer token on the receiver and use the event ID to ignore retries.", color:"#d1a0ff" },
  email: { name:"Email", label:"SMTP password", recipient:"Recipient address", hint:"Use a verified sender and one recipient. Enter your SMTP credentials or an app password. Choose the encryption mode your provider supports.", color:"#ffb57a" },
  discord: { name:"Discord", label:"Discord webhook URL", hint:"In your channel settings, open Integrations and create a webhook. Paste its URL here.", path:siDiscord.path, color:"#98a3ff" },
  slack: { name:"Slack", label:"Slack webhook URL", hint:"Enable Incoming Webhooks in your Slack app, choose a channel and paste its hooks.slack.com URL.", color:"#e199d4" },
  telegram: { name:"Telegram", label:"Bot token", recipient:"Chat ID", hint:"Create a bot with BotFather. Start a conversation or add the bot to a group. Use the numeric chat ID, including any leading minus sign.", path:siTelegram.path, color:"#6cc5ff" },
  ntfy: { name:"ntfy.sh", label:"Topic", hint:"Subscribe to the same topic on ntfy.sh. Use 12–64 random letters, numbers, hyphens or underscores. Anyone who knows the topic can read these updates.", path:siNtfy.path, color:"#78d4d7" },
  pushbullet: { name:"Pushbullet", label:"Access token", hint:"Create an access token in Pushbullet account settings. Notes go to all devices on that account.", path:siPushbullet.path, color:"#93ce92" },
  pushover: { name:"Pushover", label:"Application token", recipient:"User or group key", hint:"Register an application on Pushover and copy its API token. Add your user key or a delivery group key.", color:"#ffb669" },
};

export function AgentIcon({provider}:{provider:Provider}) {
  const {path,color}=agents[provider];
  return <span aria-hidden="true" style={{color}}>
    {path ? <svg width="20" height="20" viewBox="0 0 24 24" fill="currentColor"><path d={path}/></svg>
      : provider==="gotify"?<BellRing size={20}/>:provider==="webhook"?<Webhook size={20}/>:provider==="email"?<Mail size={20}/>:provider==="slack"?<Hash size={20}/>:<Smartphone size={20}/>}
  </span>;
}
