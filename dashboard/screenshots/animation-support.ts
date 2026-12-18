import { expect, type Page } from '@playwright/test'

import { open, type Theme } from './site-support'

// Helpers shared by the specs of the website's animations, each given the
// animation's name and, to open it, the path of its page.

export const animation = (page: Page, name: string) => page.locator(`figure[data-slot=animation][data-animation=${name}]`)

export const stepOf = async (page: Page, name: string) => Number(await animation(page, name).getAttribute('data-step'))

// openMoving leaves motion on, unlike the other site tests.
export async function openMoving(page: Page, path: string, name: string, theme: Theme, width: number) {
  const errors = await open(page, path, theme, width, undefined, { motion: true })
  await animation(page, name).scrollIntoViewIfNeeded()
  await expect(animation(page, name)).toHaveAttribute('data-state', 'playing')
  return errors
}

export const waitForStep = (page: Page, name: string, step: number) =>
  expect.poll(() => stepOf(page, name), { timeout: 30_000 }).toBeGreaterThanOrEqual(step)
