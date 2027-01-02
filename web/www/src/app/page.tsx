import Image from "next/image";
import Link from "next/link";
import { ArrowUpRight, Library, ListChecks, CirclePlay, HardDrive, Plus, Expand } from "lucide-react";
import { siGithub } from "simple-icons";
import preview from "../../public/discover.jpg";
import mark from "./icon.svg";
import { Commands, Navigation, Showcase } from "./showcase";
import { ThemeMenu } from "./theme";

const year = new Date().getUTCFullYear();
const repo = "https://github.com/flagon-io/cask";
const docs = repo + "/blob/main/docs/";
const commands = `git clone https://github.com/flagon-io/cask.git cask-trial
cd cask-trial
docker compose -f compose.companion.yml up -d --build --wait
docker compose -f compose.companion.yml exec companion cat /config/setup-token`;

const features = [
  { icon: Library, title: "One library", guide: "library", text: "Point Cask at your folders. New movies and episodes appear as your collection grows." },
  { icon: ListChecks, title: "Household requests", guide: "discovery", text: "Let everyone pick what to watch. Set separate approval rules for streams and downloads." },
  { icon: CirclePlay, title: "Browser playback", guide: "playback", text: "Play directly, switch audio tracks and pick up where you left off on another device." },
  { icon: HardDrive, title: "Storage controls", guide: "retention", text: "Reserve free space, protect favorites and see which files a cleanup would remove." },
];

const questions = [
  ["Do I need Plex?", "No. Cask can stream supported local movies and shows directly to a browser. If you connect Plex too, you can choose a player for shared titles. Watch history stays separate.", "playback"],
  ["Can I keep my existing *arr stack?", "Yes. The companion setup starts with an empty library. You can add read-only media mounts, connect your existing services and compare results before handing over any workflow.", "coexistence"],
  ["Can I watch while a download is running?", "The optional torrent engine supports early playback for eligible single-video releases. Start time depends on available peers, file format and your server. External download clients and season packs still need to finish importing.", "torrent"],
  ["Does Cask include movies or shows?", "No. Bring your own media and use sources you have permission to access. You can play local files without connecting an indexer or download client.", "sources"],
  ["Is it ready to replace my whole setup?", "No. Cask is still in development and changing quickly. Keep your current setup running while you test playback, imports, storage rules and backup recovery on a separate sample library.", "readiness"],
];

function Brand() {
  return <a href="#top" className="brand"><Image src={mark} width={40} height={40} alt="" unoptimized/>Cask</a>;
}

export default function Home() {
  return (
    <>
      <a className="skip" href="#main">Skip to content</a>
      <header>
        <div className="wrap bar">
          <Brand/>
          <Navigation>
            <a href="#features">Features</a>
            <a href="#install">Installation</a>
            <a href="#faq">FAQ</a>
            <a href={repo + "#readme"}>Docs <ArrowUpRight size={15}/></a>
          </Navigation>
          <div className="tools">
            <a className="tool" href={repo} aria-label="Cask on GitHub">
              <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden><path fill="currentColor" d={siGithub.path}/></svg>
            </a>
            <ThemeMenu/>
            <a className="primary start" href="#install">Get started</a>
          </div>
        </div>
      </header>
      <main id="main">
        <Showcase docs={docs}/>
        <section className="wrap features" id="features" aria-label="Features">
          {features.map(({ icon: Icon, title, text, guide }) => (
            <a key={title} href={docs + guide + ".md"}>
              <Icon size={29} strokeWidth={1.65}/>
              <h2>{title} <ArrowUpRight size={16}/></h2>
              <p>{text}</p>
            </a>
          ))}
        </section>
        <section className="wrap split tour">
          <div>
            <p className="eyebrow">Inside Cask</p>
            <h2>Find your next watch.</h2>
            <p>Browse movies and series, check which episodes you already have and follow a request from search to playback.</p>
            <a className="more" href={docs + "discovery.md"}>Explore discovery <ArrowUpRight size={17}/></a>
          </div>
          <Link prefetch={false} className="preview" href="/discover.jpg" aria-label="Open full-size screenshot of Discover with sample titles">
            <Image src={preview} alt="Cask Discover with a featured movie, filters and rows of sample titles" unoptimized/>
            <Expand size={18}/>
          </Link>
        </section>
        <section className="wrap split" id="install">
          <div>
            <p className="eyebrow">Installation</p>
            <h2>Try Cask alongside your stack.</h2>
            <p>From an empty folder, use Git and Docker Compose to start a separate instance with an empty library on your computer. Keep your existing services running while Cask is in development.</p>
            <a className="more" href={docs + "companion.md"}>Read the companion guide <ArrowUpRight size={17}/></a>
          </div>
          <div>
            <Commands commands={commands}/>
            <p className="note">Open <a href="http://127.0.0.1:18081/">127.0.0.1:18081</a> on the Docker host and use the private setup code to create your owner account. Start with sample files.</p>
          </div>
        </section>
        <section className="wrap split" id="faq">
          <div>
            <p className="eyebrow">FAQ</p>
            <h2>Before you start.</h2>
          </div>
          <div>{questions.map(([q, answer, guide]) => (
            <details key={q}>
              <summary>{q}<Plus size={20}/></summary>
              <p>{answer} <a href={docs + guide + ".md"}>Read the {guide} guide</a>.</p>
            </details>
          ))}</div>
        </section>
      </main>
      <footer className="wrap">
        <Brand/>
        <div className="resources">
          <a href={repo + "/blob/main/LICENSE"}>MIT license</a>
          <a href={repo + "/issues"}>Report an issue <ArrowUpRight size={15}/></a>
        </div>
        <div className="legal">
          <a href="https://www.flagon.io/contact">Contact</a>
          <a href="https://www.flagon.io/terms">Terms</a>
          <a href="https://www.flagon.io/privacy">Privacy</a>
        </div>
        <a className="company" href="https://www.flagon.io/">
          <Image src="/flagon-mark.svg" width={24} height={24} alt=""/>
          © {year} Flagon, Inc.
        </a>
      </footer>
    </>
  );
}
