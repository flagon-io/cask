// Keep the full wordmark consistent across
// the navigation, sign-in screen and pre-rendered share card.
export function Lettering({ height }: { height: number }) {
  return (
    <svg
      aria-hidden="true"
      width={(height * 348) / 126}
      height={height}
      viewBox="-102 0 348 126"
      fill="#fff9f1"
    >
      <path d="M-4 42H-28C-31 31 -39 25 -51 25C-69 25 -78 39 -78 62C-78 85 -69 99 -51 99C-39 99 -31 93 -28 81H-4C-8 105 -25 119 -51 119C-82 119 -101 97 -101 62C-101 28 -82 5 -51 5C-25 5 -8 19 -4 42Z" />
      <path
        fillRule="evenodd"
        d="M3 61C4 44 18 32 41 32C62 32 75 42 75 63V117H55V107C50 115 42 119 30 119C12 119 1 109 1 94C1 78 13 70 33 68L54 66V63C54 54 49 49 40 49C31 49 26 53 24 61ZM54 80L36 82Q22 84 22 93Q22 103 35 103C46 103 54 96 54 86Z"
      />
      <path d="M84 92H105C106 100 112 103 122 103C131 103 136 100 136 94C136 88 130 86 118 84C96 80 86 74 86 59C86 43 100 32 121 32C142 32 155 42 156 58H135Q133 48 120 48C112 48 107 51 107 57C107 62 112 64 126 67C148 71 158 77 158 92C158 109 144 119 121 119C99 119 86 110 84 92Z" />
      <path d="M168 7H190V69L219 34H245L212 70L246 117H220L197 85L190 92V117H168Z" />
    </svg>
  );
}
