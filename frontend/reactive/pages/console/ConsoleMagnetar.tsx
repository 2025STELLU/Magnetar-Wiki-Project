import * as React from 'react'

export default function ConsoleMagnetar() {
  const id = React.useId()
  return (
    <svg aria-hidden="true" focusable="false" viewBox="0 0 480 210">
      <defs>
        <radialGradient id={id + 'halo'}>
          <stop stopColor="#c2fdff" />
          <stop offset=".19" stopColor="#6adfff" stopOpacity=".72" />
          <stop offset=".48" stopColor="#448fff" stopOpacity=".39" />
          <stop offset="1" stopColor="#5378ff" stopOpacity="0" />
        </radialGradient>
        <radialGradient id={id + 'star'} cx=".33" cy=".32" r=".72">
          <stop stopColor="white" />
          <stop offset=".55" stopColor="#e2ffff" />
          <stop offset=".89" stopColor="#64c6ff" />
          <stop offset="1" stopColor="#b4ffff" />
        </radialGradient>
        <linearGradient id={id + 'jet'} x2="0" y2="1">
          <stop stopColor="#67eaff" stopOpacity="0" />
          <stop offset=".5" stopColor="#fff" />
          <stop offset="1" stopColor="#67eaff" stopOpacity="0" />
        </linearGradient>
      </defs>
      <g fill="#bceeff">
        <path d="M93 68h2v2h-2z M131 141h2v2h-2z M341 162h2v2h-2z M403 43h2v2h-2z M451 117h2v2h-2z" />
        <path d="M151 42l1 6 6 1-6 1-1 6-1-6-6-1 6-1z M401 132l1 4 4 1-4 1-1 4-1-4-4-1 4-1z" />
      </g>
      <g transform="translate(280 105) rotate(-19)">
        <circle r="116" fill={`url(#${id}halo)`} />
        <g fill="none" stroke="#9cdcff">
          <ellipse rx="211" ry="66" opacity=".18" />
          <ellipse rx="175" ry="44" opacity=".46" strokeDasharray="2 6" />
          <ellipse rx="145" ry="25" opacity=".43" />
          <circle r="64" opacity=".22" strokeDasharray="1 4" />
          <circle r="36" opacity=".55" strokeDasharray="32 5 2 12" />
          {[-1, 1].map(side => (
            <g key={side} transform={`scale(${side} 1)`} stroke="#c4fbff">
              {[48, 78, 112, 152].map((w, i) => (
                <path
                  key={w}
                  data-field=""
                  pathLength="1"
                  opacity={0.82 - 0.16 * i}
                  d={`M3 -17 C${w / 3} ${-w},${w} ${-w / 2},${w} 0 S${w / 3} ${w},3 17`}
                />
              ))}
              <circle cx="126" cy="-30.5" r="3" fill="#abedff" />
              <circle cx="170" cy="39" r="2" fill="white" />
            </g>
          ))}
        </g>
        <path d="M-10 -127H10L2 0L10 127H-10L-2 0Z" fill={`url(#${id}jet)`} opacity=".55" />
        <rect x="-1" y="-127" width="2" height="254" fill={`url(#${id}jet)`} />
        <circle r="24" fill={`url(#${id}star)`} stroke="#fff" />
        <path d="M-145 0a145 25 0 0 0 290 0" fill="none" stroke="#c9faff" strokeWidth="1.5" />
      </g>
    </svg>
  )
}
