// Condensed capitals drawn on the same baseline for the rail and share card.
export function Lettering({ height }: { height: number }) {
  return (
    <svg
      aria-hidden="true"
      width={height * 2}
      height={height}
      viewBox="0 0 200 100"
      fill="#fff9f1"
    >
      <path d="M41 39H25V27Q25 22 21 22Q17 22 17 27V73Q17 78 21 78Q25 78 25 73V58H41V72Q41 92 21 92Q1 92 1 72V28Q1 8 21 8Q41 8 41 28Z" />
      <path fillRule="evenodd" d="M49 91L60 9H82L93 91H77L76 76H66L65 91ZM67 62H75L71 24Z" />
      <path d="M140 35H125V27Q125 22 121 22Q117 22 117 27V31C117 41 141 48 141 66V73Q141 92 121 92Q101 92 101 73V61H117V73Q117 78 121 78Q125 78 125 73V69C125 57 101 51 101 33V27Q101 8 121 8Q140 8 140 27Z" />
      <path d="M153 9H169V41L181 9H198L182 47L199 91H181L169 55V91H153Z" />
    </svg>
  );
}
