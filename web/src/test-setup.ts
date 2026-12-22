import '@testing-library/jest-dom/vitest'
import { cleanup } from '@testing-library/react'
import { afterEach } from 'vitest'

// Vitest globals are off, so Testing Library does not unmount between tests.
afterEach(cleanup)

// jsdom has no modal <dialog>; see test/dialog.ts.
import './test/dialog'
