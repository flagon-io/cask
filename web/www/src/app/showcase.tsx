"use client";

import Image from "next/image";
import { ArrowRight, BookOpen, Check, ChevronLeft, ChevronRight, Copy, Menu, Pause, Play, X } from "lucide-react";
import { useState } from "react";

const scenes = [
  {
    image: "horizon",
    title: "Your media.",
    accent: "Your rules.",
    description: "Cask is an open source, self-hosted media server. Organize your library, manage requests and stream movies and shows straight from your browser.",
    guide: "playback",
    link: "Explore playback",
  },
  {
    image: "passage",
    title: "Press play.",
    accent: "Start early.",
    description: "Watch a supported movie or episode while it downloads. Cask’s optional torrent engine fetches the opening and seek data first.",
    guide: "torrent",
    link: "How streaming works",
  },
  {
    image: "neon",
    title: "Keep what",
    accent: "you love.",
    description: "Pin your favorites, set storage limits and protect requests from specific people. Review which files would go before enabling cleanup.",
    guide: "retention",
    link: "Explore storage rules",
  },
];

export function Navigation({ children }: { children: React.ReactNode }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="navigation" onKeyDown={e => {
      if (e.key === "Escape") {
        setOpen(false);
        e.currentTarget.querySelector("button")?.focus();
      }
    }} onBlur={e => {
      if (!e.currentTarget.contains(e.relatedTarget)) setOpen(false);
    }}>
      <button aria-label={open ? "Close menu" : "Open menu"} aria-expanded={open}
        aria-controls="menu" onClick={() => setOpen(!open)}>
        {open ? <X /> : <Menu />}
      </button>
      <nav id="menu" aria-label="Main" data-open={open} onClick={() => setOpen(false)}>
        {children}
      </nav>
    </div>
  );
}

export function Showcase({ docs }: { docs: string }) {
  const [index, select] = useState(0);
  const [playing, setPlaying] = useState(true);
  const scene = scenes[index];
  function show(i: number) {
    setPlaying(false);
    select((i + scenes.length) % scenes.length);
  }
  return (
    <section aria-label="Cask highlights" aria-roledescription="carousel" className="hero" data-playing={playing}>
      <div className="scenery" aria-hidden>
        {scenes.map(({image}, i) => (
          <Image key={image} src={`/${image}.webp`} alt="" fill unoptimized
            className={i === index ? "active" : ""} preload={i === 0} />
        ))}
      </div>
      <div className="wrap stage">
        <div className="intro">
          <p className="stageTag">In development</p>
          {/* Every slide takes up space, so the page doesn't move when they change. */}
          <div className="slides" aria-live={playing ? "off" : "polite"}>
            {scenes.map((s, i) => {
              const Title = i === index ? "h1" : "p";
              return (
                <div key={s.image} aria-hidden={i !== index}>
                  <Title className="headline">{s.title}<br/><span>{s.accent}</span></Title>
                  <p className="lead">{s.description}</p>
                </div>
              );
            })}
          </div>
          <div className="actions">
            <a className="primary" href="#install">Get started <ArrowRight size={18}/></a>
            <a className="secondary" href={docs + scene.guide + ".md"}>
              <BookOpen size={17}/>{scene.link}
            </a>
          </div>
        </div>
        <div className="sceneControls">
          <button className="round play" aria-label={playing ? "Pause highlights" : "Play highlights"}
            onClick={() => setPlaying(!playing)}>{playing ? <Pause/> : <Play/>}</button>
          {/* The progress bar is a CSS animation. When it fills, the next slide shows. */}
          <div className="steps" onAnimationEnd={() => select((index + 1) % scenes.length)}>
            {scenes.map((s, i) => (
              <button key={s.image} aria-label={`Show highlight ${i+1}. ${s.title} ${s.accent}`}
                aria-current={index === i} onClick={() => show(i)}/>
            ))}
          </div>
          <button className="round" aria-label="Previous highlight"
            onClick={() => show(index - 1)}><ChevronLeft/></button>
          <button className="round" aria-label="Next highlight"
            onClick={() => show(index + 1)}><ChevronRight/></button>
        </div>
      </div>
    </section>
  );
}

// Enough highlighting for plain shell commands: program, flags, and paths or URLs.
function highlight(commands: string) {
  return commands.split(/(\s+)/).map((word, i, words) => {
    const kind = i === 0 || words[i-1].includes("\n") ? "program"
      : word.startsWith("-") ? "flag"
      : word.includes("/") ? "path" : "";
    return kind ? <span key={i} className={kind}>{word}</span> : word;
  });
}

export function Commands({ commands }: { commands: string }) {
  const [result, setResult] = useState("");
  async function copy() {
    try {
      await navigator.clipboard.writeText(commands);
      setResult("Copied");
    } catch {
      setResult("Select the commands below to copy manually");
    }
    setTimeout(() => setResult(""), 4000);
  }
  return (
    <div className="terminal">
      <div><span>Terminal</span>
        <button onClick={copy} aria-label="Copy commands">
          {result === "Copied" ? <Check size={16}/> : <Copy size={16}/>}
          <span aria-live="polite">{result || "Copy"}</span>
        </button>
      </div>
      <pre tabIndex={0}><code>{highlight(commands)}</code></pre>
    </div>
  );
}
