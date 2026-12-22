import { type ReactNode, useEffect, useId, useRef } from 'react'
import { Icon } from './Icon'

/**
 * A modal dialog on the native `<dialog>`: the browser traps focus, makes the page inert,
 * closes on Esc and returns focus to what opened it. On phones it is a bottom sheet.
 * The body is only mounted while open, so its state resets each time.
 */
export function Sheet({
  open,
  onClose,
  title,
  children,
}: {
  open: boolean
  onClose: () => void
  title: string
  children: ReactNode
}) {
  const ref = useRef<HTMLDialogElement>(null)
  const titleId = useId()

  useEffect(() => {
    const d = ref.current
    if (!d) return
    if (open && !d.open) d.showModal()
    else if (!open && d.open) d.close()
  }, [open])

  return (
    // biome-ignore lint/a11y/useKeyWithClickEvents: the backdrop click is a pointer shortcut; Esc and the Close button are the keyboard routes
    <dialog
      ref={ref}
      aria-labelledby={titleId}
      // Esc and d.close() both end in "close"; clicks on the backdrop land on the dialog itself.
      onCancel={(e) => {
        e.preventDefault()
        onClose()
      }}
      onClose={() => open && onClose()}
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose()
      }}
      className="m-0 mt-auto max-h-[90dvh] w-full max-w-none overflow-y-auto rounded-t-lg border border-border bg-surface p-0 text-ink shadow-[var(--shadow-pop)] backdrop:bg-black/40 sm:m-auto sm:max-w-lg sm:rounded-lg"
    >
      {open && (
        <div className="flex flex-col gap-4 p-5">
          <header className="flex items-start justify-between gap-3">
            <h2 id={titleId} className="font-serif text-[22px] font-semibold leading-7">
              {title}
            </h2>
            <button
              type="button"
              aria-label="Close"
              onClick={onClose}
              className="grid size-8 place-items-center rounded-md hover:bg-surface-2"
            >
              <Icon name="close" className="size-4" />
            </button>
          </header>
          {children}
        </div>
      )}
    </dialog>
  )
}
