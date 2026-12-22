import type { ImportDetail } from '../../api/hooks/imports'

/**
 * Slot for the CSV column-mapping form (T16). Shown on the import page while a CSV waits in
 * `needs_input/unknown_layout`. Submitting resolves the import with `csvProfile`; until that
 * exists the server answers 400, so this only explains the way around.
 */
export function CsvMapping(_props: { detail: ImportDetail }) {
  return (
    <p className="text-sm text-ink-muted">
      Column mapping is not available yet. Until it is, export OFX or QFX from your bank if it
      offers one, which imports without any mapping.
    </p>
  )
}
