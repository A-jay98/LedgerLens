/**
 * jsdom lacks HTMLDialogElement.showModal/close. This stand-in sets `open`, fires the
 * `close` event and (like the browser) turns Esc into a close, so Sheet can be tested.
 */
const proto = globalThis.HTMLDialogElement?.prototype as HTMLDialogElement | undefined

if (proto && !proto.showModal) {
  proto.showModal = function showModal(this: HTMLDialogElement) {
    this.setAttribute('open', '')
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      e.preventDefault()
      this.close()
    }
    document.addEventListener('keydown', onKey)
    this.addEventListener('close', () => document.removeEventListener('keydown', onKey), {
      once: true,
    })
    const first = this.querySelector<HTMLElement>('button, [href], input, select, textarea')
    first?.focus()
  }
  proto.close = function close(this: HTMLDialogElement) {
    if (!this.hasAttribute('open')) return
    this.removeAttribute('open')
    this.dispatchEvent(new Event('close'))
  }
}
