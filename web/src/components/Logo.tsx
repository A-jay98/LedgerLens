/** "Breakdown lens": magnifier whose glass is a three-segment ring. */
export function Logo({ className = 'size-6' }: { className?: string }) {
  const ring = {
    cx: 14,
    cy: 14,
    r: 8.5,
    fill: 'none',
    strokeWidth: 3.6,
    transform: 'rotate(-90 14 14)',
  }
  return (
    <svg viewBox="0 0 32 32" aria-hidden="true" className={className}>
      <circle {...ring} stroke="var(--brand)" strokeDasharray="26 53.41" />
      <circle {...ring} stroke="var(--warn)" strokeDasharray="15 53.41" strokeDashoffset="-28" />
      <circle {...ring} stroke="var(--ink)" strokeDasharray="6.4 53.41" strokeDashoffset="-45" />
      <path d="M20.6 20.6 27.5 27.5" stroke="var(--ink)" strokeWidth="3.6" strokeLinecap="round" />
    </svg>
  )
}

/** `compact` drops the word on narrow phones (it stays for screen readers) to leave room for icons. */
export function Wordmark({ compact = false }: { compact?: boolean }) {
  return (
    <span className="flex items-center gap-2.5 font-serif text-[19px] font-semibold leading-none">
      <Logo className="size-[26px]" />
      <span className={compact ? 'max-[430px]:sr-only' : undefined}>LedgerLens</span>
    </span>
  )
}
