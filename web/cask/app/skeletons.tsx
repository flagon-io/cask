import { Skeleton } from "@/components/ui/skeleton";
import type { CSSProperties } from "react";

function Block({
  width = "100%",
  height = 12,
}: {
  width?: CSSProperties["width"];
  height?: number;
}) {
  return <Skeleton aria-hidden style={{ width, height }} />;
}
export function Lines({ label }: { label: string }) {
  return (
    <div className="bone-lines" role="status" aria-label={label}>
      <Block width="94%" />
      <Block width="68%" />
    </div>
  );
}
export function Rows({
  label,
  count = 4,
  toolbar = false,
  posters = false,
}: {
  label: string;
  count?: number;
  toolbar?: boolean;
  posters?: boolean;
}) {
  return (
    <div className="surface bone-list" role="status" aria-label={label}>
      {toolbar && (
        <div className="table-toolbar">
          <div className="section-title">
            <Block width={114} height={20} />
            <Block width={112} height={36} />
          </div>
          <div className="filters">
            <Block width={196} height={36} />
            <Block width={232} height={36} />
          </div>
        </div>
      )}
      {Array.from({ length: count }, (_, i) => (
        <div className="bone-row" key={i} aria-hidden>
          {posters && <Block width={42} height={63} />}
          <div className="bone-lines">
            <Block width={["54%", "74%", "48%", "66%"][i % 4]} height={14} />
            <Block width="35%" height={10} />
          </div>
          <Block width={66} height={23} />
        </div>
      ))}
    </div>
  );
}
export function Cards({ label }: { label: string }) {
  return (
    <div className="connection-grid" role="status" aria-label={label}>
      {[0, 1, 2].map((i) => (
        <div
          className="surface source connection-card bone-card"
          key={i}
          aria-hidden
        >
          <Block width="50%" height={18} />
          <Block width="80%" />
          <Block width="35%" />
          <Block width={96} height={32} />
        </div>
      ))}
    </div>
  );
}
export function SignInSkeleton() {
  return (
    <div
      role="status"
      aria-label="Checking your account"
      className="bone-login"
    >
      <Block width="40%" height={28} />
      <Block height={42} />
      <Block width="22%" />
      <Block height={42} />
      <Block width="22%" />
      <Block height={42} />
      <Block height={42} />
    </div>
  );
}
export function Covers({ home }: { home: boolean }) {
  return (
    <div role="status" aria-label="Loading titles" className="bone-covers">
      {home && (
        <div aria-hidden className="featured-title">
          <div className="featured-content">
            <Block width="26%" />
            <Block width="68%" height={34} />
            <div className="featured-overview">
              <Block width="93%" />
              <Block width="80%" />
            </div>
            <Block width={118} height={36} />
          </div>
        </div>
      )}
      <div className="shelf" aria-hidden>
        <div className="shelf-head">
          <Block width={174} height={20} />
        </div>
        <div className={home ? "covers rail" : "covers"}>
          {Array.from({ length: home ? 8 : 12 }, (_, i) => (
            <div className="cover" key={i}>
              <Skeleton className="poster" />
              <Block width={i % 2 ? "84%" : "62%"} height={14} />
              <Block width="37%" height={10} />
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}
export function ServiceSkeleton() {
  return (
    <div className="stream-rail" aria-hidden>
      {Array.from({ length: 16 }, (_, i) => (
        <div className="stream-tile" key={i}>
          <Skeleton className="stream-logo" />
          <Skeleton style={{ width: "68%", height: 11 }} />
        </div>
      ))}
    </div>
  );
}
export function ActivitySkeleton({added=false}:{added?:boolean}) {
  return <div className="shelf activity-row" aria-hidden>
    <div className="shelf-head"><Block width={150} height={18}/></div>
    <div className="activity-track">
      {Array.from({length:added?10:5},(_,i)=>added?
        <div className="added-tile" key={i}><Skeleton className="art-frame"/><Block width="80%" height={18}/><Block width="60%" height={28}/></div>:
        <Skeleton className="recent-card" key={i}/>)}
    </div>
  </div>;
}
export function ExploreSkeleton() {
  return (
    <div className="explore">
      <div className="explore-head">
        <h1>Discover</h1>
        <div className="bone-search">
          <Block height={39} />
        </div>
        <Block width={112} height={14} />
      </div>
      <div className="browse-tools bone-tools" aria-hidden>
        <div className="tabs">
          <Block width={136} height={31} />
        </div>
        <Block width={122} height={34} />
        <Block width={84} height={34} />
        <Block width={108} height={34} />
      </div>
      <div className="streaming">
        <ServiceSkeleton />
      </div>
      <ActivitySkeleton added/>
      <ActivitySkeleton/>
      <Covers home />
    </div>
  );
}
