// Isometric switch stack, drawn on the same grid as its cabling.
export function NetworkArt() {
  return <svg className="network-art" viewBox="0 0 270 116" fill="none" aria-hidden="true">
    <defs>
      <linearGradient id="lid" x2="1" y2="1"><stop stopColor="#254648"/><stop offset="1" stopColor="#142529"/></linearGradient>
      <pattern id="dots" width="12" height="12" patternUnits="userSpaceOnUse"><circle cx="2" cy="2" r=".8" fill="#67b7ab" opacity=".4"/></pattern>
      <linearGradient id="fade"><stop stopColor="white" stopOpacity="0"/><stop offset=".4" stopColor="white"/><stop offset="1" stopColor="white" stopOpacity=".2"/></linearGradient>
      <mask id="gridMask"><rect width="270" height="116" fill="url(#fade)"/></mask>
      <g id="switch" strokeLinejoin="round">
        <path d="M80 39 131 13 206 48 154 75Z" fill="url(#lid)" stroke="#54857e"/>
        <path d="M80 39 154 75V89L80 53Z" fill="#172d32" stroke="#416662"/>
        <path d="M154 75 206 48V62L154 89Z" fill="#132326" stroke="#416662"/>
        <path d="M80 39 154 75 206 48" stroke="#67d5b3"/>
        <g transform="matrix(1 .485 0 1 86 46)">
          {[0,1,2,3,4,5,6].map(n => <rect key={n} x={n*7} width="5" height="6" rx=".7" fill="#091415" stroke="#547f76" strokeWidth=".7"/>)}
          <path d="M54 3h3m3 0h3" stroke="#79f5bd" strokeWidth="2"/>
        </g>
        <path d="M167 74v5m4-7v5m4-7v5m4-7v5m4-7v5m4-7v5m4-7v5" stroke="#456963"/>
      </g>
    </defs>
    <rect width="270" height="116" fill="url(#dots)" mask="url(#gridMask)"/>
    <g stroke="#3d8876" strokeWidth="1.2">
      <path d="M102 48 69 32H27m166 30 46-23h21M60 103h33l27-13m53-7 31 16h46" strokeDasharray="3 3"/>
      <path d="M94 72 57 90H13m174-44 28-14V17m-19 50 31 15h30"/>
    </g>
    <g fill="#6de3b9">{[[57,90],[215,17],[227,82],[69,32],[204,99],[239,39]].map(([x,y]) => <circle key={x} cx={x} cy={y} r="2.4"/>)}</g>
    <use href="#switch" y="17"/><use href="#switch"/>
    <path d="m131 36 15 1-1 7m1-7-15 8m24 4-15-1 1-7m-1 7 15-8" stroke="#72dcbc" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round"/>
  </svg>
}
