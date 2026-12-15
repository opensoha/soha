import type { CSSProperties } from 'react'

interface IconProps {
  className?: string
  size?: number
  style?: CSSProperties
}

function Svg({
  children,
  className,
  size = 14,
  style,
}: IconProps & { children: React.ReactNode }) {
  return (
    <svg
      aria-hidden="true"
      className={className ? `soha-chat-icon ${className}` : 'soha-chat-icon'}
      fill="none"
      height={size}
      stroke="currentColor"
      strokeLinecap="round"
      strokeLinejoin="round"
      strokeWidth={1.6}
      style={style}
      viewBox="0 0 16 16"
      width={size}
    >
      {children}
    </svg>
  )
}

export const ArrowUpIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="M8 13V3.5" />
    <path d="M4 7.2 8 3.2l4 4" />
  </Svg>
)

export const ArrowDownIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="M8 3v9.5" />
    <path d="M4 8.8 8 12.8l4-4" />
  </Svg>
)

export const ArrowLeftIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="M13 8H3.5" />
    <path d="M7.2 4 3.2 8l4 4" />
  </Svg>
)

export const PlusIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="M8 3v10" />
    <path d="M3 8h10" />
  </Svg>
)

export const CloseIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="m4 4 8 8" />
    <path d="m12 4-8 8" />
  </Svg>
)

export const CheckIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="m3.5 8.5 3 3 6-6.5" />
  </Svg>
)

export const CheckCircleIcon = (p: IconProps) => (
  <Svg {...p}>
    <circle cx="8" cy="8" r="6" />
    <path d="m5.5 8.2 1.8 1.8 3.4-3.6" />
  </Svg>
)

export const CloseCircleIcon = (p: IconProps) => (
  <Svg {...p}>
    <circle cx="8" cy="8" r="6" />
    <path d="m6 6 4 4" />
    <path d="m10 6-4 4" />
  </Svg>
)

export const ClockIcon = (p: IconProps) => (
  <Svg {...p}>
    <circle cx="8" cy="8" r="6" />
    <path d="M8 4.8V8l2.2 1.4" />
  </Svg>
)

export const ChevronDownIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="m4 6 4 4 4-4" />
  </Svg>
)

export const ChevronUpIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="m4 10 4-4 4 4" />
  </Svg>
)

export const ChevronRightIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="m6 4 4 4-4 4" />
  </Svg>
)

export const MenuIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="M2.5 4.5h11" />
    <path d="M2.5 8h11" />
    <path d="M2.5 11.5h11" />
  </Svg>
)

export const SearchIcon = (p: IconProps) => (
  <Svg {...p}>
    <circle cx="7" cy="7" r="4.5" />
    <path d="m10.5 10.5 3 3" />
  </Svg>
)

export const MessageIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="M2.5 3.5h11v7.5H6.5l-3 2.3V11H2.5z" />
  </Svg>
)

export const CommentIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="M3 4h10v6.5H6l-2.5 2V10.5H3z" />
    <path d="M5.5 7.2h5" />
  </Svg>
)

export const CopyIcon = (p: IconProps) => (
  <Svg {...p}>
    <rect height="8" rx="1.2" width="7" x="6" y="5.5" />
    <path d="M4 10.5H3.5a1 1 0 0 1-1-1v-6a1 1 0 0 1 1-1h5a1 1 0 0 1 1 1v.8" />
  </Svg>
)

export const ImageIcon = (p: IconProps) => (
  <Svg {...p}>
    <rect height="10" rx="1.4" width="12" x="2" y="3" />
    <circle cx="5.5" cy="6.2" r="1" />
    <path d="m3.2 11.5 3.2-3.2 2.2 2 2-2.2 2.2 3.4" />
  </Svg>
)

export const FileIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="M4 2.5h5.2L12.5 5.8v7.7a1 1 0 0 1-1 1h-7a1 1 0 0 1-1-1v-10a1 1 0 0 1 1-1z" />
    <path d="M9 2.5v3.5h3.5" />
    <path d="M5.8 8.5h4.4" />
    <path d="M5.8 11h3" />
  </Svg>
)

export const FolderIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="M2.2 4.5a1 1 0 0 1 1-1h3.1l1.2 1.4h5.3a1 1 0 0 1 1 1V12a1 1 0 0 1-1 1H3.2a1 1 0 0 1-1-1z" />
  </Svg>
)

export const FolderOpenIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="M2.2 4.5a1 1 0 0 1 1-1h3.1l1.2 1.4h5.3a1 1 0 0 1 1 1V12a1 1 0 0 1-1 1H3.2a1 1 0 0 1-1-1z" />
  </Svg>
)

export const BookIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="M3 2.8h4.2a1.3 1.3 0 0 1 1.3 1.3v9.1a1.1 1.1 0 0 0-1.1-.8H3z" />
    <path d="M13 2.8H8.8a1.3 1.3 0 0 0-1.3 1.3v9.1a1.1 1.1 0 0 1 1.1-.8H13z" />
  </Svg>
)

export const ExperimentIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="M6 2.5h4" />
    <path d="M6.8 2.5v3.3l-3.4 5.8a1.2 1.2 0 0 0 1 1.9h7.2a1.2 1.2 0 0 0 1-1.9L9.2 5.8V2.5" />
    <path d="M5.2 9.5h5.6" />
  </Svg>
)

export const RobotIcon = (p: IconProps) => (
  <Svg {...p}>
    <rect height="7.5" rx="1.8" width="10" x="3" y="5" />
    <path d="M8 2.5V5" />
    <circle cx="6.2" cy="8.5" r=".7" />
    <circle cx="9.8" cy="8.5" r=".7" />
  </Svg>
)

export const ListIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="M5 4.2h8.5" />
    <path d="M5 8h8.5" />
    <path d="M5 11.8h8.5" />
    <circle cx="2.7" cy="4.2" r=".6" />
    <circle cx="2.7" cy="8" r=".6" />
    <circle cx="2.7" cy="11.8" r=".6" />
  </Svg>
)

export const FileTextIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="M4 2.5h5.5L12.5 5.5v8H4z" />
    <path d="M6 7.5h4" />
    <path d="M6 10.2h4" />
  </Svg>
)

export const UserIcon = (p: IconProps) => (
  <Svg {...p}>
    <circle cx="8" cy="5.5" r="2.5" />
    <path d="M3.2 13.5a4.8 4.8 0 0 1 9.6 0" />
  </Svg>
)

export const CompassIcon = (p: IconProps) => (
  <Svg {...p}>
    <circle cx="8" cy="8" r="6" />
    <path d="m10.5 5.5-1.5 3.6-3.5 1.4 1.4-3.6z" />
  </Svg>
)

export const ToolIcon = (p: IconProps) => (
  <Svg {...p}>
    <path d="M10.8 2.8a3.2 3.2 0 0 0-3.7 4.4L3.2 11.1a1 1 0 0 0 1.4 1.4l3.9-3.9a3.2 3.2 0 0 0 4.4-3.7l-1.9 1.9-1.6-1.6z" />
  </Svg>
)

export const SettingsIcon = (p: IconProps) => (
  <Svg {...p}>
    <circle cx="8" cy="8" r="2.2" />
    <path d="M8 2.2v1.3M8 12.5v1.3M2.2 8h1.3M12.5 8h1.3M3.9 3.9l.9.9M11.2 11.2l.9.9M12.1 3.9l-.9.9M4.8 11.2l-.9.9" />
  </Svg>
)

export const StopIcon = (p: IconProps) => (
  <Svg {...p}>
    <rect fill="currentColor" height="7" rx="1.2" width="7" x="4.5" y="4.5" />
  </Svg>
)

export const ArchiveIcon = (p: IconProps) => (
  <Svg {...p}>
    <rect height="2.8" rx=".8" width="12" x="2" y="2.8" />
    <path d="M3.2 5.6v6.8a1 1 0 0 0 1 1h7.6a1 1 0 0 0 1-1V5.6" />
    <path d="M6.5 8.8h3" />
  </Svg>
)

export const SpinnerIcon = (p: IconProps) => (
  <Svg {...p} className={p.className ? `is-spinning ${p.className}` : 'is-spinning'}>
    <path d="M8 2.5a5.5 5.5 0 1 1-5.5 5.5" />
  </Svg>
)
