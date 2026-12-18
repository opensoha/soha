import Icon from '@ant-design/icons'
import type { CSSProperties, ReactNode } from 'react'
import './animated-icon.css'

type HeyaIconName =
  | 'chat'
  | 'search'
  | 'tasks'
  | 'results'
  | 'calendar'
  | 'identity'
  | 'settings'
  | 'workbench'

const heyaShapes: Record<HeyaIconName, ReactNode> = {
  chat: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M21 11a8 8 0 0 1-8 8H6l-3 3v-7a8 8 0 0 1-1-4 8 8 0 0 1 8-8h3a8 8 0 0 1 8 8Z"
      />
      {[7, 11, 15].map((x, index) => (
        <circle
          key={x}
          className="soha-icon-dot"
          data-step={index}
          cx={x}
          cy="11"
          r="1"
          fill="currentColor"
          stroke="none"
        />
      ))}
    </>
  ),
  search: (
    <>
      <circle className="soha-icon-draw" pathLength="1" cx="10" cy="10" r="6.5" />
      <path className="soha-icon-handle" d="m15 15 5.5 5.5" />
      <path className="soha-icon-scan" pathLength="1" d="M6.5 10h7" />
    </>
  ),
  tasks: (
    <>
      {[6, 12, 18].map((y, index) => (
        <g key={y} data-step={index}>
          <path className="soha-icon-check" pathLength="1" d={`m3 ${y} 2 2 3-4`} />
          <path className="soha-icon-draw" pathLength="1" d={`M12 ${y}h8`} />
        </g>
      ))}
    </>
  ),
  results: (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M13.5 3H5v18h14V8.5L13.5 3Z" />
      <path className="soha-icon-fold" d="M13.5 3v5.5H19" />
      {[12, 15, 18].map((y, index) => (
        <path
          key={y}
          data-step={index}
          className="soha-icon-write"
          pathLength="1"
          d={`M8 ${y}h${index === 2 ? 5 : 8}`}
        />
      ))}
    </>
  ),
  calendar: (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M4 5h16v16H4V5Zm0 5h16M8 3v4m8-4v4" />
      <g className="soha-icon-page">
        {[
          { x: 8, y: 13 },
          { x: 14, y: 13 },
          { x: 8, y: 17 },
          { x: 14, y: 17 },
        ].map(({ x, y }, index) => (
          <rect
            key={index}
            className="soha-icon-cell"
            data-step={index}
            x={x}
            y={y}
            width="2"
            height="2"
            rx="0.5"
            fill="currentColor"
            stroke="none"
          />
        ))}
      </g>
    </>
  ),
  identity: (
    <>
      <g className="soha-icon-face">
        <circle cx="12" cy="7.5" r="4" />
        <g className="soha-icon-eyes" fill="currentColor" stroke="none">
          <circle cx="10.6" cy="7.5" r="0.45" />
          <circle cx="13.4" cy="7.5" r="0.45" />
        </g>
      </g>
      <path className="soha-icon-draw" pathLength="1" d="M4.5 21v-2a7.5 7.5 0 0 1 15 0v2" />
    </>
  ),
  settings: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="m9.5 3-.6 2-1.5.9-2-.5-2.5 4.3 1.5 1.5v1.8l-1.5 1.5 2.5 4.3 2-.5 1.5.9.6 2h5l.6-2 1.5-.9 2 .5 2.5-4.3-1.5-1.5v-1.8l1.5-1.5-2.5-4.3-2 .5-1.5-.9-.6-2h-5Z"
      />
      <circle className="soha-icon-knob" cx="12" cy="12" r="3" />
    </>
  ),
  workbench: (
    <>
      {[
        { x: 3, y: 3 },
        { x: 14, y: 3 },
        { x: 3, y: 14 },
        { x: 14, y: 14 },
      ].map(({ x, y }, index) => (
        <rect
          key={index}
          className="soha-icon-tile"
          data-step={index}
          x={x}
          y={y}
          width="7"
          height="7"
          rx="1.3"
        />
      ))}
    </>
  ),
}

const menuShapes = {
  home: (
    <>
      <path className="soha-icon-draw" pathLength="1" d="m3 10 9-7 9 7v11h-7v-7h-4v7H3Z" />
    </>
  ),
  gauge: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M4 19a10 10 0 1 1 16 0M5 12h2m10 0h2M7 6l1 2m8-2-1 2"
      />
      <path className="soha-icon-write" pathLength="1" d="m12 14 4-4" />
      <circle cx="12" cy="14" r="1.5" />
    </>
  ),
  server: (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M3 3h18v8H3Zm0 10h18v8H3Z" />
      <path className="soha-icon-write" pathLength="1" d="M12 7h5m-5 10h5" />
      <circle className="soha-icon-dot" cx="7" cy="7" r=".8" />
      <circle className="soha-icon-dot" data-step="1" cx="7" cy="17" r=".8" />
    </>
  ),
  desktop: (
    <>
      <rect className="soha-icon-draw" pathLength="1" x="3" y="3" width="18" height="13" rx="1.5" />
      <path className="soha-icon-write" pathLength="1" d="M12 16v5m-5 0h10" />
    </>
  ),
  cluster: (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M12 8v5M5 16v-3h14v3" />
      <rect className="soha-icon-tile" x="9" y="2" width="6" height="6" rx="1" />
      <rect className="soha-icon-tile" data-step="1" x="2" y="16" width="6" height="6" rx="1" />
      <rect className="soha-icon-tile" data-step="2" x="16" y="16" width="6" height="6" rx="1" />
    </>
  ),
  puzzle: (
    <path
      className="soha-icon-draw"
      pathLength="1"
      d="M4 4h6V3a2 2 0 0 1 4 0v1h6v6h1a2 2 0 0 1 0 4h-1v6h-6v-1a2 2 0 0 0-4 0v1H4v-6h1a2 2 0 0 0 0-4H4Z"
    />
  ),
  shield: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="m12 2 9 4v6c0 5-6 9-9 10-3-1-9-5-9-10V6Z"
      />
      <path className="soha-icon-check" pathLength="1" d="m8 12 3 3 5-6" />
    </>
  ),
  boxes: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="m12 2 5 3v6l-5 3-5-3V5Zm0 6 5-3m-5 3L7 5m5 3v6M7 11l-5 3v6l5 3 5-3 5 3 5-3v-6l-5-3"
      />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="m2 14 5 3 5-3 5 3 5-3M7 17v6m5-9v6m5-3v6"
      />
    </>
  ),
  network: (
    <>
      <path className="soha-icon-draw" pathLength="1" d="m9 7-4 9m10-9 4 9M8 19h8" />
      <circle className="soha-icon-tile" cx="12" cy="5" r="3" />
      <circle className="soha-icon-tile" data-step="1" cx="5" cy="19" r="3" />
      <circle className="soha-icon-tile" data-step="2" cx="19" cy="19" r="3" />
    </>
  ),
  waves: (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M2 6c4-6 6 6 10 0s6 6 10 0" />
      <path
        className="soha-icon-draw"
        data-step="1"
        pathLength="1"
        d="M2 12c4-6 6 6 10 0s6 6 10 0"
      />
      <path
        className="soha-icon-draw"
        data-step="2"
        pathLength="1"
        d="M2 18c4-6 6 6 10 0s6 6 10 0"
      />
    </>
  ),
  globe: (
    <>
      <circle className="soha-icon-draw" pathLength="1" cx="12" cy="12" r="10" />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="M2 12h20M12 2c6 5 6 15 0 20-6-5-6-15 0-20Z"
      />
    </>
  ),
  bell: (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M5 9a7 7 0 0 1 14 0v6l2 3H3l2-3ZM9 21h6" />
      <path className="soha-icon-write" pathLength="1" d="M12 2V1" />
    </>
  ),
  users: (
    <>
      <circle className="soha-icon-tile" cx="9" cy="7" r="4" />
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M2 21v-2a7 7 0 0 1 14 0v2M16 3a4 4 0 0 1 0 8m3 3a6 6 0 0 1 3 5v2"
      />
    </>
  ),
  bot: (
    <>
      <rect className="soha-icon-draw" pathLength="1" x="4" y="6" width="16" height="15" rx="3" />
      <path d="M12 6V2m-2 0h4M1 12v4m22-4v4" />
      <g className="soha-icon-eyes">
        <circle cx="8" cy="12" r="1" />
        <circle cx="16" cy="12" r="1" />
      </g>
      <path className="soha-icon-write" pathLength="1" d="M8 17h8" />
    </>
  ),
  image: (
    <>
      <rect className="soha-icon-draw" pathLength="1" x="3" y="3" width="18" height="18" rx="2" />
      <circle className="soha-icon-dot" cx="8" cy="8" r="1.5" />
      <path className="soha-icon-write" pathLength="1" d="m3 17 5-5 4 4 4-6 5 7" />
    </>
  ),
  blocks: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="m12 2 9 5v10l-9 5-9-5V7Zm0 10 9-5m-9 5L3 7m9 5v10"
      />
      <path className="soha-icon-write" pathLength="1" d="m7.5 4.5 9 5v4" />
    </>
  ),
  flavor: (
    <>
      <rect className="soha-icon-draw" pathLength="1" x="5" y="5" width="14" height="14" rx="2" />
      <rect className="soha-icon-tile" x="9" y="9" width="6" height="6" rx="1" />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="M9 2v3m6-3v3M9 19v3m6-3v3M2 9h3m-3 6h3m14-6h3m-3 6h3"
      />
    </>
  ),
  code: (
    <>
      <path className="soha-icon-draw" pathLength="1" d="m7 6-5 6 5 6m10-12 5 6-5 6" />
      <path className="soha-icon-write" pathLength="1" d="m14 3-4 18" />
    </>
  ),
  activity: (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M7 12h10M12 12V5h5" />
      <rect className="soha-icon-tile" x="1" y="9" width="6" height="6" rx="1.5" />
      <rect className="soha-icon-tile" data-step="1" x="17" y="2" width="6" height="6" rx="1.5" />
      <rect className="soha-icon-tile" data-step="2" x="17" y="9" width="6" height="6" rx="1.5" />
    </>
  ),
  history: (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M3 10a9 9 0 1 1 1 7M3 4v6h6" />
      <path className="soha-icon-write" pathLength="1" d="M12 7v5l3 2" />
    </>
  ),
  info: (
    <>
      <circle className="soha-icon-draw" pathLength="1" cx="12" cy="12" r="10" />
      <path className="soha-icon-write" pathLength="1" d="M11 11h1v6m-1 0h2" />
      <circle className="soha-icon-dot" cx="12" cy="7" r=".7" />
    </>
  ),
  sync: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M3 10a9 9 0 0 1 16-5l2 3m0-6v6h-6M21 14a9 9 0 0 1-16 5l-2-3m0 6v-6h6"
      />
    </>
  ),
  'panels-top-left': (
    <>
      <rect className="soha-icon-draw" pathLength="1" x="2" y="3" width="20" height="18" rx="2" />
      <path className="soha-icon-write" pathLength="1" d="M2 8h20M8 8v13" />
    </>
  ),
  megaphone: (
    <>
      <path className="soha-icon-draw" pathLength="1" d="m3 9 17-6v16L3 13Zm2 5 2 7h4l-3-6" />
      <path className="soha-icon-write" pathLength="1" d="M16 5v12M23 9v4" />
    </>
  ),
  'menu-square': (
    <>
      <rect className="soha-icon-draw" pathLength="1" x="3" y="3" width="18" height="18" rx="2" />
      <path className="soha-icon-write" pathLength="1" d="M7 8h10m-10 4h10m-10 4h10" />
    </>
  ),
  'file-clock': (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M10 21H4V3h10l5 5v3M14 3v5h5M7 8h3m-3 4h3m-3 4h2"
      />
      <circle className="soha-icon-draw" pathLength="1" cx="17" cy="17" r="5" />
      <path className="soha-icon-write" pathLength="1" d="M17 14v3l2 1" />
    </>
  ),
  siren: (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M6 18v-6a6 6 0 0 1 12 0v6M3 18h18v4H3Z" />
      <path className="soha-icon-write" pathLength="1" d="M12 1v2M3 5l2 2m14 0 2-2M1 12h2m18 0h2" />
    </>
  ),
  docker: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M2 13h15c2 0 3-1 3-3l2 2c0 7-5 10-11 10-5 0-9-3-9-9Z"
      />
      <path className="soha-icon-write" pathLength="1" d="M4 13V9h4v4m0-4V5h4v8m0-4h4v4M8 9h4" />
      <circle className="soha-icon-dot" cx="6" cy="17" r=".6" />
    </>
  ),
  book: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M12 5C9 2 5 2 2 3v17c4-1 7-1 10 2 3-3 6-3 10-2V3c-3-1-7-1-10 2Zm0 0v17"
      />
      <path className="soha-icon-write" pathLength="1" d="M5 7h4m6 0h4M5 11h4m6 0h4" />
    </>
  ),
  inspect: (
    <>
      <rect className="soha-icon-draw" pathLength="1" x="2" y="2" width="17" height="17" rx="2" />
      <path className="soha-icon-write" pathLength="1" d="M5 6h9M5 10h3m-3 4h3" />
      <circle className="soha-icon-draw" pathLength="1" cx="15" cy="15" r="4" />
      <path className="soha-icon-handle" d="m18 18 4 4" />
    </>
  ),
  key: (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M14 10a6 6 0 1 0-4 4l3 3h3v3h4v-4Z" />
      <circle className="soha-icon-dot" cx="7" cy="7" r="1" />
    </>
  ),
  link: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="m10 6 3-3a5 5 0 0 1 8 8l-3 3m-4 4-3 3a5 5 0 0 1-8-8l3-3"
      />
      <path className="soha-icon-write" pathLength="1" d="m8 16 8-8" />
    </>
  ),
  palette: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M12 2a10 10 0 1 0 0 20h1a3 3 0 0 0 2-5c-1-1 0-3 2-3h2a3 3 0 0 0 3-3c0-5-5-9-10-9Z"
      />
      {[
        [7, 8],
        [12, 6],
        [17, 8],
        [6, 13],
      ].map(([x, y], i) => (
        <circle key={i} className="soha-icon-dot" data-step={i} cx={x} cy={y} r="1" />
      ))}
    </>
  ),
  'radio-tower': (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="m12 9-5 13m5-13 5 13M9 17h6M5 3a9 9 0 0 0 0 12M19 3a9 9 0 0 1 0 12"
      />
      <path className="soha-icon-write" pathLength="1" d="M8 6a4 4 0 0 0 0 6m8-6a4 4 0 0 1 0 6" />
      <circle className="soha-icon-dot" cx="12" cy="9" r="1" />
    </>
  ),
  storage: (
    <>
      <ellipse className="soha-icon-draw" pathLength="1" cx="12" cy="5" rx="9" ry="3" />
      <path className="soha-icon-draw" pathLength="1" d="M3 5v14c0 4 18 4 18 0V5" />
      <path className="soha-icon-write" pathLength="1" d="M3 12c0 4 18 4 18 0" />
    </>
  ),
  inbox: (
    <>
      <polyline
        className="soha-icon-draw"
        pathLength="1"
        points="22 12 16 12 14 15 10 15 8 12 2 12"
      />
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z"
      />
    </>
  ),
  maximize: (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M8 3H5a2 2 0 0 0-2 2v3" />
      <path className="soha-icon-draw" pathLength="1" d="M21 8V5a2 2 0 0 0-2-2h-3" />
      <path className="soha-icon-draw" pathLength="1" d="M3 16v3a2 2 0 0 0 2 2h3" />
      <path className="soha-icon-draw" pathLength="1" d="M16 21h3a2 2 0 0 0 2-2v-3" />
    </>
  ),
  moon: <path className="soha-icon-draw" pathLength="1" d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z" />,
  sun: (
    <>
      <circle className="soha-icon-draw" pathLength="1" cx="12" cy="12" r="4" />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="M12 2v2m0 16v2M4.93 4.93l1.41 1.41m11.32 11.32 1.41 1.41M2 12h2m16 0h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41"
      />
    </>
  ),
  'chevron-right': <path className="soha-icon-draw" pathLength="1" d="m9 18 6-6-6-6" />,
  'circle-help': (
    <>
      <circle className="soha-icon-draw" pathLength="1" cx="12" cy="12" r="10" />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="M9.09 9a3 3 0 0 1 5.83 1c0 2-3 3-3 3m.08 4h.01"
      />
    </>
  ),
  'file-plus': (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"
      />
      <path className="soha-icon-write" pathLength="1" d="M14 2v4a2 2 0 0 0 2 2h4M9 15h6m-3-3v6" />
    </>
  ),
  'git-branch': (
    <>
      <line className="soha-icon-draw" pathLength="1" x1="6" x2="6" y1="3" y2="15" />
      <circle className="soha-icon-draw" pathLength="1" cx="18" cy="6" r="3" />
      <circle className="soha-icon-draw" pathLength="1" cx="6" cy="18" r="3" />
      <path className="soha-icon-write" pathLength="1" d="M18 9a9 9 0 0 1-9 9" />
    </>
  ),
  languages: (
    <path
      className="soha-icon-draw"
      pathLength="1"
      d="m5 8 6 6m-7 0 6-6 2-3M2 5h12M7 2h1m14 20-5-10-5 10m2-4h6"
    />
  ),
  layers: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="m12.83 2.18a2 2 0 0 0-1.66 0L2.6 6.08a1 1 0 0 0 0 1.83l8.58 3.91a2 2 0 0 0 1.66 0l8.58-3.9a1 1 0 0 0 0-1.83Z"
      />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="m2 12 8.58 3.91a2 2 0 0 0 1.66 0L20.8 12M2 17l8.58 3.91a2 2 0 0 0 1.66 0L20.8 17"
      />
    </>
  ),
  'layout-grid': (
    <>
      {[
        [3, 3],
        [14, 3],
        [14, 14],
        [3, 14],
      ].map(([x, y], index) => (
        <rect
          key={`${x}-${y}`}
          className="soha-icon-tile"
          data-step={index}
          x={x}
          y={y}
          width="7"
          height="7"
          rx="1"
        />
      ))}
    </>
  ),
  'log-out': (
    <path
      className="soha-icon-draw"
      pathLength="1"
      d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4m7 14 5-5-5-5m5 5H9"
    />
  ),
  mail: (
    <>
      <rect className="soha-icon-draw" pathLength="1" width="20" height="16" x="2" y="4" rx="2" />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="m22 7-8.97 5.7a1.94 1.94 0 0 1-2.06 0L2 7"
      />
    </>
  ),
  map: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M14.106 5.553a2 2 0 0 0 1.788 0l3.659-1.83A1 1 0 0 1 21 4.619v12.764a1 1 0 0 1-.553.894l-4.553 2.277a2 2 0 0 1-1.788 0l-4.212-2.106a2 2 0 0 0-1.788 0l-3.659 1.83A1 1 0 0 1 3 19.381V6.618a1 1 0 0 1 .553-.894l4.553-2.277a2 2 0 0 1 1.788 0Z"
      />
      <path className="soha-icon-write" pathLength="1" d="M15 5.764v15M9 3.236v15" />
    </>
  ),
  'map-pin': (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M20 10c0 4.993-5.539 10.193-7.399 11.799a1 1 0 0 1-1.202 0C9.539 20.193 4 14.993 4 10a8 8 0 0 1 16 0"
      />
      <circle className="soha-icon-dot" cx="12" cy="10" r="3" />
    </>
  ),
  'maximize-2': (
    <>
      <polyline className="soha-icon-draw" pathLength="1" points="15 3 21 3 21 9" />
      <polyline className="soha-icon-draw" pathLength="1" points="9 21 3 21 3 15" />
      <line className="soha-icon-write" pathLength="1" x1="21" x2="14" y1="3" y2="10" />
      <line className="soha-icon-write" pathLength="1" x1="3" x2="10" y1="21" y2="14" />
    </>
  ),
  minimize: (
    <path
      className="soha-icon-draw"
      pathLength="1"
      d="M8 3v3a2 2 0 0 1-2 2H3m18 0h-3a2 2 0 0 1-2-2V3M3 16h3a2 2 0 0 1 2 2v3m8 0v-3a2 2 0 0 1 2-2h3"
    />
  ),
  'minimize-2': (
    <>
      <polyline className="soha-icon-draw" pathLength="1" points="4 14 10 14 10 20" />
      <polyline className="soha-icon-draw" pathLength="1" points="20 10 14 10 14 4" />
      <line className="soha-icon-write" pathLength="1" x1="14" x2="21" y1="10" y2="3" />
      <line className="soha-icon-write" pathLength="1" x1="3" x2="10" y1="21" y2="14" />
    </>
  ),
  'panel-left-close': (
    <>
      <rect className="soha-icon-draw" pathLength="1" width="18" height="18" x="3" y="3" rx="2" />
      <path className="soha-icon-write" pathLength="1" d="M9 3v18m7-6-3-3 3-3" />
    </>
  ),
  'panel-left-open': (
    <>
      <rect className="soha-icon-draw" pathLength="1" width="18" height="18" x="3" y="3" rx="2" />
      <path className="soha-icon-write" pathLength="1" d="M9 3v18m5-12 3 3-3 3" />
    </>
  ),
  'panel-right': (
    <>
      <rect className="soha-icon-draw" pathLength="1" width="18" height="18" x="3" y="3" rx="2" />
      <path className="soha-icon-write" pathLength="1" d="M15 3v18" />
    </>
  ),
  'rotate-ccw': (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8"
      />
      <path className="soha-icon-write" pathLength="1" d="M3 3v5h5" />
    </>
  ),
  sparkles: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M9.937 15.5A2 2 0 0 0 8.5 14.063l-6.135-1.582a.5.5 0 0 1 0-.962L8.5 9.936A2 2 0 0 0 9.937 8.5l1.582-6.135a.5.5 0 0 1 .963 0L14.063 8.5A2 2 0 0 0 15.5 9.937l6.135 1.581a.5.5 0 0 1 0 .964L15.5 14.063a2 2 0 0 0-1.437 1.437l-1.582 6.135a.5.5 0 0 1-.963 0Z"
      />
      <path className="soha-icon-write" pathLength="1" d="M20 3v4m2-2h-4M4 17v2m1-1H3" />
    </>
  ),
  star: (
    <polygon
      className="soha-icon-draw"
      pathLength="1"
      points="12 2 15.09 8.26 22 9.27 17 14.14 18.18 21.02 12 17.77 5.82 21.02 7 14.14 2 9.27 8.91 8.26 12 2"
    />
  ),
  tags: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M13.172 2a2 2 0 0 1 1.414.586l6.71 6.71a2.4 2.4 0 0 1 0 3.408l-4.592 4.592a2.4 2.4 0 0 1-3.408 0l-6.71-6.71A2 2 0 0 1 6 9.172V3a1 1 0 0 1 1-1Z"
      />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="M2 7v6.172a2 2 0 0 0 .586 1.414l6.71 6.71a2.4 2.4 0 0 0 3.191.193"
      />
      <circle className="soha-icon-dot" cx="10.5" cy="6.5" r=".5" fill="currentColor" />
    </>
  ),
  x: <path className="soha-icon-draw" pathLength="1" d="M18 6 6 18M6 6l12 12" />,
  'alert-triangle': (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3Z"
      />
      <path className="soha-icon-write" pathLength="1" d="M12 9v4m0 4h.01" />
    </>
  ),
  'arrow-down': <path className="soha-icon-draw" pathLength="1" d="M12 5v14m7-7-7 7-7-7" />,
  'arrow-left': <path className="soha-icon-draw" pathLength="1" d="m12 19-7-7 7-7m7 7H5" />,
  'arrow-left-right': (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M8 3 4 7l4 4M4 7h16" />
      <path className="soha-icon-write" pathLength="1" d="m16 21 4-4-4-4m4 4H4" />
    </>
  ),
  'arrow-right': <path className="soha-icon-draw" pathLength="1" d="M5 12h14m-7-7 7 7-7 7" />,
  'arrow-up': <path className="soha-icon-draw" pathLength="1" d="m5 12 7-7 7 7m-7-7v14" />,
  check: <path className="soha-icon-check" pathLength="1" d="M20 6 9 17l-5-5" />,
  'check-circle': (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M21.801 10A10 10 0 1 1 17 3.335" />
      <path className="soha-icon-check" pathLength="1" d="m9 11 3 3L22 4" />
    </>
  ),
  'chevron-down': <path className="soha-icon-draw" pathLength="1" d="m6 9 6 6 6-6" />,
  'circle-stop': (
    <>
      <circle className="soha-icon-draw" pathLength="1" cx="12" cy="12" r="10" />
      <rect className="soha-icon-write" pathLength="1" width="6" height="6" x="9" y="9" rx="1" />
    </>
  ),
  clock: (
    <>
      <circle className="soha-icon-draw" pathLength="1" cx="12" cy="12" r="10" />
      <polyline className="soha-icon-write" pathLength="1" points="12 6 12 12 16 14" />
    </>
  ),
  'cloud-download': (
    <>
      <path className="soha-icon-write" pathLength="1" d="M12 13v8" />
      <path className="soha-icon-draw" pathLength="1" d="m8 17 4 4 4-4" />
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M4.393 15.269A7 7 0 1 1 15.71 8h1.79a4.5 4.5 0 0 1 2.436 8.284"
      />
    </>
  ),
  'cloud-upload': (
    <>
      <path
        className="soha-icon-write"
        pathLength="1"
        d="M12 13v8m-8-6.1A4 4 0 0 1 7 8a5 5 0 0 1 9.9-1 4.5 4.5 0 0 1 2.5 8.2"
      />
      <path className="soha-icon-draw" pathLength="1" d="m8 17 4-4 4 4" />
    </>
  ),
  copy: (
    <>
      <rect
        className="soha-icon-draw"
        pathLength="1"
        width="14"
        height="14"
        x="8"
        y="8"
        rx="2"
        ry="2"
      />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"
      />
    </>
  ),
  diff: (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M12 3v14M5 10h14M5 21h14" />
    </>
  ),
  download: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"
      />
      <polyline className="soha-icon-write" pathLength="1" points="7 10 12 15 17 10" />
      <line className="soha-icon-write" pathLength="1" x1="12" x2="12" y1="15" y2="3" />
    </>
  ),
  'external-link': (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M15 3h6v6M10 14 21 3" />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"
      />
    </>
  ),
  eye: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M2.062 12.348a1 1 0 0 1 0-.696 10.75 10.75 0 0 1 19.876 0 1 1 0 0 1 0 .696 10.75 10.75 0 0 1-19.876 0"
      />
      <circle className="soha-icon-dot" cx="12" cy="12" r="3" />
    </>
  ),
  'flask-conical': (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M14 2v6a2 2 0 0 0 .245.96l5.51 10.08A2 2 0 0 1 18 22H6a2 2 0 0 1-1.755-2.96l5.51-10.08A2 2 0 0 0 10 8V2"
      />
      <path className="soha-icon-write" pathLength="1" d="M6.453 15h11.094M8.5 2h7" />
    </>
  ),
  import: (
    <>
      <path className="soha-icon-write" pathLength="1" d="M12 3v12m-4-4 4 4 4-4" />
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M8 5H4a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2V7a2 2 0 0 0-2-2h-4"
      />
    </>
  ),
  list: (
    <path
      className="soha-icon-draw"
      pathLength="1"
      d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01"
    />
  ),
  loader: <path d="M21 12a9 9 0 1 1-6.219-8.56" />,
  lock: (
    <>
      <rect
        className="soha-icon-draw"
        pathLength="1"
        width="18"
        height="11"
        x="3"
        y="11"
        rx="2"
        ry="2"
      />
      <path className="soha-icon-write" pathLength="1" d="M7 11V7a5 5 0 0 1 10 0v4" />
    </>
  ),
  'minus-circle': (
    <>
      <circle className="soha-icon-draw" pathLength="1" cx="12" cy="12" r="10" />
      <path className="soha-icon-write" pathLength="1" d="M8 12h8" />
    </>
  ),
  'more-horizontal': (
    <>
      <circle
        className="soha-icon-dot"
        data-step="0"
        cx="12"
        cy="12"
        r="1.25"
        fill="currentColor"
        stroke="none"
      />
      <circle
        className="soha-icon-dot"
        data-step="1"
        cx="19"
        cy="12"
        r="1.25"
        fill="currentColor"
        stroke="none"
      />
      <circle
        className="soha-icon-dot"
        data-step="2"
        cx="5"
        cy="12"
        r="1.25"
        fill="currentColor"
        stroke="none"
      />
    </>
  ),
  'more-vertical': (
    <>
      <circle
        className="soha-icon-dot"
        data-step="0"
        cx="12"
        cy="12"
        r="1.25"
        fill="currentColor"
        stroke="none"
      />
      <circle
        className="soha-icon-dot"
        data-step="1"
        cx="12"
        cy="5"
        r="1.25"
        fill="currentColor"
        stroke="none"
      />
      <circle
        className="soha-icon-dot"
        data-step="2"
        cx="12"
        cy="19"
        r="1.25"
        fill="currentColor"
        stroke="none"
      />
    </>
  ),
  pencil: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M21.174 6.812a1 1 0 0 0-3.986-3.987L3.842 16.174a2 2 0 0 0-.5.83l-1.321 4.352a.5.5 0 0 0 .623.622l4.353-1.32a2 2 0 0 0 .83-.497z"
      />
      <path className="soha-icon-write" pathLength="1" d="m15 5 4 4" />
    </>
  ),
  'play-circle': (
    <>
      <circle className="soha-icon-draw" pathLength="1" cx="12" cy="12" r="10" />
      <polygon className="soha-icon-write" pathLength="1" points="10 8 16 12 10 16 10 8" />
    </>
  ),
  plus: <path className="soha-icon-draw" pathLength="1" d="M5 12h14M12 5v14" />,
  'qr-code': (
    <>
      <rect className="soha-icon-draw" pathLength="1" width="5" height="5" x="3" y="3" rx="1" />
      <rect className="soha-icon-draw" pathLength="1" width="5" height="5" x="16" y="3" rx="1" />
      <rect className="soha-icon-draw" pathLength="1" width="5" height="5" x="3" y="16" rx="1" />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="M21 16h-3a2 2 0 0 0-2 2v3m5 0v.01M12 7v3a2 2 0 0 1-2 2H7m-4 0h.01M12 3h.01M12 16v.01M16 12h1m4 0v.01M12 21v-1"
      />
    </>
  ),
  'refresh-cw': (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"
      />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="M21 3v5h-5M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16"
      />
      <path className="soha-icon-write" pathLength="1" d="M8 16H3v5" />
    </>
  ),
  rocket: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M4.5 16.5c-1.5 1.26-2 5-2 5s3.74-.5 5-2c.71-.84.7-2.13-.09-2.91a2.18 2.18 0 0 0-2.91-.09zM12 15l-3-3a22 22 0 0 1 2-3.95A12.88 12.88 0 0 1 22 2c0 2.72-.78 7.5-6 11a22.35 22.35 0 0 1-4 2z"
      />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="M9 12H4s.55-3.03 2-4c1.62-1.08 5 0 5 0m1 7v5s3.03-.55 4-2c1.08-1.62 0-5 0-5"
      />
    </>
  ),
  'rotate-cw': (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8"
      />
      <path className="soha-icon-write" pathLength="1" d="M21 3v5h-5" />
    </>
  ),
  save: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M15.2 3a2 2 0 0 1 1.4.6l3.8 3.8a2 2 0 0 1 .6 1.4V19a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z"
      />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="M17 21v-7a1 1 0 0 0-1-1H8a1 1 0 0 0-1 1v7M7 3v4a1 1 0 0 0 1 1h7"
      />
    </>
  ),
  send: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M14.536 21.686a.5.5 0 0 0 .937-.024l6.5-19a.496.496 0 0 0-.635-.635l-19 6.5a.5.5 0 0 0-.024.937l7.93 3.18a2 2 0 0 1 1.112 1.11z"
      />
      <path className="soha-icon-write" pathLength="1" d="m21.854 2.147-10.94 10.939" />
    </>
  ),
  'shield-check': (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"
      />
      <path className="soha-icon-check" pathLength="1" d="m9 12 2 2 4-4" />
    </>
  ),
  'star-filled': (
    <polygon
      className="soha-icon-draw"
      pathLength="1"
      fill="currentColor"
      points="12 2 15.09 8.26 22 9.27 17 14.14 18.18 21.02 12 17.77 5.82 21.02 7 14.14 2 9.27 8.91 8.26 12 2"
    />
  ),
  'trash-2': (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M3 6h18m-2 0v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"
      />
      <line className="soha-icon-write" pathLength="1" x1="10" x2="10" y1="11" y2="17" />
      <line className="soha-icon-write" pathLength="1" x1="14" x2="14" y1="11" y2="17" />
    </>
  ),
  'undo-2': (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M9 14 4 9l5-5" />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="M4 9h10.5a5.5 5.5 0 0 1 5.5 5.5a5.5 5.5 0 0 1-5.5 5.5H11"
      />
    </>
  ),
  upload: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"
      />
      <polyline className="soha-icon-write" pathLength="1" points="17 8 12 3 7 8" />
      <line className="soha-icon-write" pathLength="1" x1="12" x2="12" y1="3" y2="15" />
    </>
  ),
  'x-circle': (
    <>
      <circle className="soha-icon-draw" pathLength="1" cx="12" cy="12" r="10" />
      <path className="soha-icon-write" pathLength="1" d="m15 9-6 6m0-6 6 6" />
    </>
  ),
  wrench: (
    <path
      className="soha-icon-draw"
      pathLength="1"
      d="M21 3a6 6 0 0 1-8 8L5 21a2 2 0 0 1-3-3l10-8a6 6 0 0 1 8-8l-4 4 2 2Z"
    />
  ),
  'file-pen': (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M12.5 22H18a2 2 0 0 0 2-2V7l-5-5H6a2 2 0 0 0-2 2v9.5"
      />
      <path className="soha-icon-write" pathLength="1" d="M14 2v4a2 2 0 0 0 2 2h4" />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="M13.378 15.626a1 1 0 1 0-3.004-3.004l-5.01 5.012a2 2 0 0 0-.506.854l-.837 2.87a.5.5 0 0 0 .62.62l2.87-.837a2 2 0 0 0 .854-.506z"
      />
    </>
  ),
  pause: (
    <>
      <rect className="soha-icon-draw" pathLength="1" x="14" y="4" width="4" height="16" rx="1" />
      <rect className="soha-icon-draw" pathLength="1" x="6" y="4" width="4" height="16" rx="1" />
    </>
  ),
  'pause-circle': (
    <>
      <circle className="soha-icon-draw" pathLength="1" cx="12" cy="12" r="10" />
      <line className="soha-icon-write" pathLength="1" x1="10" x2="10" y1="9" y2="15" />
      <line className="soha-icon-write" pathLength="1" x1="14" x2="14" y1="9" y2="15" />
    </>
  ),
  eraser: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="m7 21-4.3-4.3c-1-1-1-2.5 0-3.4l9.6-9.6c1-1 2.5-1 3.4 0l5.6 5.6c1 1 1 2.5 0 3.4L13 21"
      />
      <path className="soha-icon-write" pathLength="1" d="M22 21H7" />
      <path className="soha-icon-write" pathLength="1" d="m5 11 9 9" />
    </>
  ),
  'calendar-clock': (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M21 7.5V6a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h3.5"
      />
      <path className="soha-icon-write" pathLength="1" d="M16 2v4M8 2v4M3 10h5" />
      <circle className="soha-icon-draw" pathLength="1" cx="16" cy="16" r="6" />
      <path className="soha-icon-write" pathLength="1" d="M16 14v2.2l1.6 1" />
    </>
  ),
  'check-circle-filled': (
    <>
      <circle
        className="soha-icon-draw"
        pathLength="1"
        cx="12"
        cy="12"
        r="10"
        fill="currentColor"
        stroke="none"
      />
      <path
        className="soha-icon-check"
        pathLength="1"
        d="m9 12 2 2 4-4"
        stroke="var(--soha-paper)"
      />
    </>
  ),
  'panel-bottom': (
    <>
      <rect className="soha-icon-draw" pathLength="1" width="18" height="18" x="3" y="3" rx="2" />
      <path className="soha-icon-write" pathLength="1" d="M3 15h18" />
    </>
  ),
  flame: (
    <path
      className="soha-icon-draw"
      pathLength="1"
      d="M8.5 14.5A2.5 2.5 0 0 0 11 12c0-1.38-.5-2-1-3-1.072-2.143-.224-4.054 2-6 .5 2.5 2 4.9 4 6.5 2 1.6 3 3.5 3 5.5a7 7 0 1 1-14 0c0-1.153.433-2.294 1-3a2.5 2.5 0 0 0 2.5 2.5z"
    />
  ),
  'hard-drive': (
    <>
      <line className="soha-icon-write" pathLength="1" x1="22" x2="2" y1="12" y2="12" />
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z"
      />
      <circle className="soha-icon-dot" cx="6" cy="16" r="1" fill="currentColor" stroke="none" />
      <circle className="soha-icon-dot" cx="10" cy="16" r="1" fill="currentColor" stroke="none" />
    </>
  ),
  crosshair: (
    <>
      <circle className="soha-icon-draw" pathLength="1" cx="12" cy="12" r="10" />
      <line className="soha-icon-write" pathLength="1" x1="22" x2="18" y1="12" y2="12" />
      <line className="soha-icon-write" pathLength="1" x1="6" x2="2" y1="12" y2="12" />
      <line className="soha-icon-write" pathLength="1" x1="12" x2="12" y1="6" y2="2" />
      <line className="soha-icon-write" pathLength="1" x1="12" x2="12" y1="22" y2="18" />
    </>
  ),
  'eye-off': (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M10.733 5.076a10.744 10.744 0 0 1 11.205 6.575 1 1 0 0 1 0 .696 10.747 10.747 0 0 1-1.444 2.49"
      />
      <path className="soha-icon-draw" pathLength="1" d="M14.084 14.158a3 3 0 0 1-4.242-4.242" />
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M17.479 17.499a10.75 10.75 0 0 1-15.417-5.151 1 1 0 0 1 0-.696 10.75 10.75 0 0 1 4.446-5.143"
      />
      <path className="soha-icon-write" pathLength="1" d="m2 2 20 20" />
    </>
  ),
  'area-chart': (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M3 3v16a2 2 0 0 0 2 2h16" />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="M7 11.207a.5.5 0 0 1 .146-.353l2-2a.5.5 0 0 1 .708 0l3.292 3.292a.5.5 0 0 0 .708 0l4.292-4.292a.5.5 0 0 1 .854.353V16a1 1 0 0 1-1 1H8a1 1 0 0 1-1-1z"
      />
    </>
  ),
  cloud: (
    <path
      className="soha-icon-draw"
      pathLength="1"
      d="M17.5 19H9a7 7 0 1 1 6.71-9h1.79a4.5 4.5 0 1 1 0 9Z"
    />
  ),
  'cloud-sync': (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M20 15.2A4.5 4.5 0 0 0 17.5 8h-1.8A7 7 0 1 0 4 14.9"
      />
      <path className="soha-icon-write" pathLength="1" d="M16 14v3h3" />
      <path className="soha-icon-write" pathLength="1" d="M8 20v-3H5" />
      <path className="soha-icon-draw" pathLength="1" d="M8.5 19.5A5 5 0 0 0 16 17" />
      <path className="soha-icon-draw" pathLength="1" d="M15.5 14.5A5 5 0 0 0 8 17" />
    </>
  ),
  unlink: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="m18.84 12.25 1.72-1.71h-.02a5.004 5.004 0 0 0-.12-7.07 5.006 5.006 0 0 0-6.95 0l-1.72 1.71"
      />
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="m5.17 11.75-1.71 1.71a5.004 5.004 0 0 0 .12 7.07 5.006 5.006 0 0 0 6.95 0l1.71-1.71"
      />
      <line className="soha-icon-write" pathLength="1" x1="8" x2="8" y1="2" y2="5" />
      <line className="soha-icon-write" pathLength="1" x1="2" x2="5" y1="8" y2="8" />
      <line className="soha-icon-write" pathLength="1" x1="16" x2="16" y1="19" y2="22" />
      <line className="soha-icon-write" pathLength="1" x1="19" x2="22" y1="16" y2="16" />
    </>
  ),
  file: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"
      />
      <path className="soha-icon-write" pathLength="1" d="M14 2v4a2 2 0 0 0 2 2h4" />
    </>
  ),
  'file-search': (
    <>
      <path className="soha-icon-write" pathLength="1" d="M14 2v4a2 2 0 0 0 2 2h4" />
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M4.268 21a2 2 0 0 0 1.727 1H18a2 2 0 0 0 2-2V7l-5-5H6a2 2 0 0 0-2 2v3"
      />
      <path className="soha-icon-write" pathLength="1" d="m9 18-1.5-1.5" />
      <circle className="soha-icon-draw" pathLength="1" cx="5" cy="14" r="3" />
    </>
  ),
  folder: (
    <path
      className="soha-icon-draw"
      pathLength="1"
      d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"
    />
  ),
  power: (
    <>
      <path className="soha-icon-write" pathLength="1" d="M12 2v10" />
      <path className="soha-icon-draw" pathLength="1" d="M18.4 6.6a9 9 0 1 1-12.77.04" />
    </>
  ),
  zap: (
    <path
      className="soha-icon-draw"
      pathLength="1"
      d="M4 14a1 1 0 0 1-.78-1.63l9.9-10.2a.5.5 0 0 1 .86.46l-1.92 6.02A1 1 0 0 0 13 10h7a1 1 0 0 1 .78 1.63l-9.9 10.2a.5.5 0 0 1-.86-.46l1.92-6.02A1 1 0 0 0 11 14z"
    />
  ),
  'chevron-left': <path className="soha-icon-draw" pathLength="1" d="m15 18-6-6 6-6" />,
  filter: <path className="soha-icon-draw" pathLength="1" d="M22 3H2l8 9.46V19l4 2v-8.54L22 3z" />,
  'line-chart': (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M3 3v16a2 2 0 0 0 2 2h16" />
      <path className="soha-icon-write" pathLength="1" d="m19 9-5 5-4-4-3 3" />
    </>
  ),
  'share-2': (
    <>
      <circle className="soha-icon-tile" cx="18" cy="5" r="3" />
      <circle className="soha-icon-tile" data-step="1" cx="6" cy="12" r="3" />
      <circle className="soha-icon-tile" data-step="2" cx="18" cy="19" r="3" />
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="m8.59 13.51 6.83 3.98m-.01-10.98-6.82 3.98"
      />
    </>
  ),
  plug: (
    <>
      <path className="soha-icon-write" pathLength="1" d="M12 22v-5M9 8V2m6 6V2" />
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M18 8v5a4 4 0 0 1-4 4h-4a4 4 0 0 1-4-4V8Z"
      />
    </>
  ),
  'file-check': (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"
      />
      <path className="soha-icon-write" pathLength="1" d="M14 2v4a2 2 0 0 0 2 2h4m-11 7 2 2 4-4" />
    </>
  ),
  'user-cog': (
    <>
      <circle className="soha-icon-draw" pathLength="1" cx="9" cy="7" r="4" />
      <path className="soha-icon-draw" pathLength="1" d="M2 21v-2a4 4 0 0 1 4-4h4" />
      <circle className="soha-icon-tile" cx="18" cy="15" r="3" />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="M18 10.5V12m0 6v1.5m4.5-4.5H21m-6 0h-1.5m7.68-3.18-1.06 1.06m-4.24 4.24-1.06 1.06m0-6.36 1.06 1.06m4.24 4.24 1.06 1.06"
      />
    </>
  ),
  lightbulb: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M15 14c.2-1 .7-1.7 1.5-2.5 1-.9 1.5-2.2 1.5-3.5A6 6 0 0 0 6 8c0 1 .2 2.2 1.5 3.5.7.7 1.3 1.5 1.5 2.5"
      />
      <path className="soha-icon-write" pathLength="1" d="M9 18h6m-5 4h4" />
    </>
  ),
  'thumbs-up': (
    <>
      <path className="soha-icon-write" pathLength="1" d="M7 10v12" />
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M15 5.88 14 10h5.83a2 2 0 0 1 1.92 2.56l-2.33 8A2 2 0 0 1 17.5 22H4a2 2 0 0 1-2-2v-8a2 2 0 0 1 2-2h2.76a2 2 0 0 0 1.79-1.11L12 2a3.13 3.13 0 0 1 3 3.88Z"
      />
    </>
  ),
  'thumbs-down': (
    <>
      <path className="soha-icon-write" pathLength="1" d="M17 14V2" />
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M9 18.12 10 14H4.17a2 2 0 0 1-1.92-2.56l2.33-8A2 2 0 0 1 6.5 2H20a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2h-2.76a2 2 0 0 0-1.79 1.11L12 22a3.13 3.13 0 0 1-3-3.88Z"
      />
    </>
  ),
  heart: (
    <path
      className="soha-icon-draw"
      pathLength="1"
      d="M19 14c1.49-1.46 3-3.21 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.76 0-3 .5-4.5 2-1.5-1.5-2.74-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4.05 3 5.5l7 7Z"
    />
  ),
  'heart-filled': (
    <path
      className="soha-icon-draw"
      pathLength="1"
      fill="currentColor"
      d="M19 14c1.49-1.46 3-3.21 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.76 0-3 .5-4.5 2-1.5-1.5-2.74-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4.05 3 5.5l7 7Z"
    />
  ),
  highlighter: (
    <>
      <path className="soha-icon-write" pathLength="1" d="m9 11-6 6v3h9l3-3" />
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="m22 12-4.6 4.6a2 2 0 0 1-2.8 0l-5.2-5.2a2 2 0 0 1 0-2.8L14 4"
      />
    </>
  ),
  'list-ordered': (
    <>
      <path className="soha-icon-write" pathLength="1" d="M10 6h11M10 12h11M10 18h11" />
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M4 6h1v4M4 10h2M6 18H4c0-1 2-2 2-3s-1-1.5-2-1"
      />
    </>
  ),
  smile: (
    <>
      <circle className="soha-icon-draw" pathLength="1" cx="12" cy="12" r="10" />
      <path className="soha-icon-write" pathLength="1" d="M8 14s1.5 2 4 2 4-2 4-2" />
      <line className="soha-icon-write" pathLength="1" x1="9" x2="9.01" y1="9" y2="9" />
      <line className="soha-icon-write" pathLength="1" x1="15" x2="15.01" y1="9" y2="9" />
    </>
  ),
  radar: (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M19.07 4.93A10 10 0 0 0 6.99 3.34M4 6h.01M2.29 9.62A10 10 0 1 0 21.31 8.35M16.24 7.76A6 6 0 1 0 8.23 16.67M12 18h.01M17.99 11.66A6 6 0 0 1 15.77 16.67"
      />
      <circle className="soha-icon-tile" cx="12" cy="12" r="2" />
      <path className="soha-icon-write" pathLength="1" d="m13.41 10.59 5.66-5.66" />
    </>
  ),
  bug: (
    <>
      <path className="soha-icon-write" pathLength="1" d="m8 2 1.88 1.88M14.12 3.88 16 2" />
      <path className="soha-icon-draw" pathLength="1" d="M9 7.13v-1a3.003 3.003 0 1 1 6 0v1" />
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M12 20c-3.3 0-6-2.7-6-6v-3a4 4 0 0 1 4-4h4a4 4 0 0 1 4 4v3c0 3.3-2.7 6-6 6"
      />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="M12 20v-9M6.53 9C4.6 8.8 3 7.1 3 5M6 13H2M3 21c0-2.1 1.7-3.9 3.8-4M20.97 5c0 2.1-1.6 3.8-3.5 4M22 13h-4M17.2 17c2.1.1 3.8 1.9 3.8 4"
      />
    </>
  ),
  'grid-2x2-plus': (
    <>
      <rect className="soha-icon-tile" x="3" y="3" width="7" height="7" rx="1" />
      <rect className="soha-icon-tile" x="14" y="3" width="7" height="7" rx="1" />
      <rect className="soha-icon-tile" x="3" y="14" width="7" height="7" rx="1" />
      <path className="soha-icon-write" pathLength="1" d="M14 17.5h7M17.5 14v7" />
    </>
  ),
  'chevrons-up-down': (
    <path className="soha-icon-draw" pathLength="1" d="m7 15 5 5 5-5M7 9l5-5 5 5" />
  ),
  'columns-3': (
    <>
      <rect className="soha-icon-tile" x="3" y="3" width="18" height="18" rx="2" />
      <path className="soha-icon-write" pathLength="1" d="M9 3v18M15 3v18" />
    </>
  ),
  'rows-3': (
    <>
      <rect className="soha-icon-tile" x="3" y="3" width="18" height="18" rx="2" />
      <path className="soha-icon-write" pathLength="1" d="M3 9h18M3 15h18" />
    </>
  ),
  pin: (
    <>
      <path className="soha-icon-write" pathLength="1" d="M12 17v5" />
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M9 10.76a2 2 0 0 1-1.11 1.79l-1.78.9A2 2 0 0 0 5 15.24V16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-.76a2 2 0 0 0-1.11-1.79l-1.78-.9A2 2 0 0 1 15 10.76V7a1 1 0 0 1 1-1 2 2 0 0 0 0-4H8a2 2 0 0 0 0 4 1 1 0 0 1 1 1z"
      />
    </>
  ),
  box: (
    <path
      className="soha-icon-draw"
      pathLength="1"
      d="m12 2 9 5v10l-9 5-9-5V7l9-5ZM3 7l9 5 9-5m-9 5v10"
    />
  ),
  database: (
    <>
      <ellipse cx="12" cy="5" rx="8" ry="3" />
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M4 5v14a8 3 0 0 0 16 0V5M4 12a8 3 0 0 0 16 0"
      />
    </>
  ),
  workflow: (
    <>
      <rect className="soha-icon-tile" x="3" y="3" width="7" height="7" rx="1" />
      <rect className="soha-icon-tile" x="14" y="14" width="7" height="7" rx="1" />
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="M6.5 10v5.5a2 2 0 0 0 2 2H14M10 6.5h5.5a2 2 0 0 1 2 2V14"
      />
    </>
  ),
  repeat: (
    <path
      className="soha-icon-draw"
      pathLength="1"
      d="m17 2 4 4-4 4m4-4H7a3 3 0 0 0-3 3v2m3 11-4-4 4-4m-4 4h14a3 3 0 0 0 3-3v-2"
    />
  ),
  'chart-pie': (
    <path
      className="soha-icon-draw"
      pathLength="1"
      d="M10 3a9 9 0 1 0 11 11H10ZM14 2v8h8a9 9 0 0 0-8-8Z"
    />
  ),
  'shield-alert': (
    <>
      <path
        className="soha-icon-draw"
        pathLength="1"
        d="m12 2 9 4v6c0 5-6 9-9 10-3-1-9-5-9-10V6Z"
      />
      <path className="soha-icon-write" pathLength="1" d="M12 8v4m0 4h.01" />
    </>
  ),
  'arrow-right-to-line': (
    <path className="soha-icon-draw" pathLength="1" d="M3 12h12m-5-5 5 5-5 5M20 4v16" />
  ),
  'door-open': (
    <path className="soha-icon-draw" pathLength="1" d="M3 21h18M6 21V6l9-3v18M15 5h3v16m-6-8v1" />
  ),
  route: (
    <>
      <circle cx="6" cy="18" r="3" />
      <circle cx="18" cy="6" r="3" />
      <path className="soha-icon-draw" pathLength="1" d="M9 18h8a3 3 0 0 0 0-6H7a3 3 0 0 1 0-6h8" />
    </>
  ),
  'file-box': (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M14 2H5v20h14V7l-5-5Zm0 0v5h5" />
      <path
        className="soha-icon-write"
        pathLength="1"
        d="m12 10 4 2v5l-4 2-4-2v-5Zm-4 2 4 2 4-2m-4 2v5"
      />
    </>
  ),
  package: (
    <>
      <path className="soha-icon-draw" pathLength="1" d="M3 8h18l-2-5H5ZM5 8v13h14V8" />
      <path className="soha-icon-write" pathLength="1" d="M10 13h4" />
    </>
  ),
} satisfies Record<string, ReactNode>

const shapes = {
  ...heyaShapes,
  ...menuShapes,
  cog: heyaShapes.settings,
  user: heyaShapes.identity,
  'clipboard-list': heyaShapes.tasks,
}

export type AnimatedIconName = keyof typeof shapes

export function AnimatedIcon({
  name,
  className,
  spin,
  style,
}: {
  name: AnimatedIconName
  className?: string
  spin?: boolean
  style?: CSSProperties
}) {
  return (
    <Icon
      className={className ? `soha-animated-icon ${className}` : 'soha-animated-icon'}
      data-icon={name}
      spin={spin}
      style={style}
      viewBox="0 0 24 24"
      aria-hidden="true"
    >
      <g
        fill="none"
        stroke="currentColor"
        strokeWidth="1.7"
        strokeLinecap="round"
        strokeLinejoin="round"
      >
        {shapes[name]}
      </g>
    </Icon>
  )
}
