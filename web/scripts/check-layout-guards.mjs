#!/usr/bin/env node
/**
 * Soha CSS Layout Guardrails
 *
 * Catches recurring CSS layout regressions before they reach the browser:
 * 1. Primary toolbars (`*-toolbar` / `*-toolbar__actions`) using `flex-wrap: nowrap`
 *    without `overflow-x: auto` (causes right-edge overflow at medium widths).
 * 2. Hardcoded stacked `position: absolute` HUD / building-bar overlays using `top: 40..90px`
 *    instead of a single flex overlay container (causes overlapping bars when HUD wraps).
 * 3. Legacy hardcoded `max-height: min(76vh, 50rem)` caps on full-screen workspace panels.
 */
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { dirname, join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'

const __dirname = dirname(fileURLToPath(import.meta.url))
const WEB_ROOT = dirname(__dirname)
const SRC_ROOT = join(WEB_ROOT, 'src')

function collectCssFiles(dir, acc = []) {
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry)
    if (statSync(full).isDirectory()) collectCssFiles(full, acc)
    else if (entry.endsWith('.css')) acc.push(full)
  }
  return acc
}

function stripComments(css) {
  return css.replace(/\/\*[\s\S]*?\*\//g, (match) => match.replace(/[^\n]/g, ' '))
}

function lineNumberAt(text, index) {
  let line = 1
  for (let i = 0; i < index; i += 1) {
    if (text.charCodeAt(i) === 10) line += 1
  }
  return line
}

export function lintCssLayoutSource(filePath, rawCss) {
  const css = stripComments(rawCss).replace(/@import\s+[^;]+;/g, (match) =>
    match.replace(/[^\n]/g, ' '),
  )
  const violations = []

  // Simple top-level & nested rule block scanner
  const blockRe = /([^{}@]+)\{([^{}]+)\}/g
  let match
  while ((match = blockRe.exec(css)) !== null) {
    const selector = match[1].trim()
    const body = match[2]
    const line = lineNumberAt(css, match.index)

    // Rule 1: Unwrapped toolbar overflow hazard
    if (
      /\.soha-[a-z0-9-]+-toolbar(?:__actions|-main)?\b/.test(selector) &&
      /flex-wrap\s*:\s*nowrap\b/.test(body) &&
      !/overflow(?:-x)?\s*:\s*(?:auto|scroll|hidden)\b/.test(body)
    ) {
      violations.push({
        file: filePath,
        line,
        rule: 'layout/no-unwrapped-toolbar-overflow',
        message: `Selector "${selector}" uses flex-wrap: nowrap without overflow containment; use flex-wrap: wrap or overflow-x: auto so controls never overflow on narrow viewports.`,
      })
    }

    // Rule 2: Hardcoded stacked absolute HUD / building-bar overlays
    if (
      /(?:__building-bar|__sub-hud|__secondary-hud)\b/.test(selector) &&
      /position\s*:\s*absolute\b/.test(body) &&
      /\btop\s*:\s*(?:4\d|5\d|6\d|7\d|8\d|9\d)px\b/.test(body)
    ) {
      violations.push({
        file: filePath,
        line,
        rule: 'layout/no-hardcoded-stacked-hud-top',
        message: `Selector "${selector}" hardcodes absolute top offset for a stacked canvas bar; wrap stacked HUD bars inside a single vertical flex overlay container.`,
      })
    }

    // Rule 3: Legacy 76vh / 50rem full-screen workspace height cap
    if (/max-height\s*:\s*min\(\s*76vh\s*,\s*50rem\s*\)/.test(body)) {
      violations.push({
        file: filePath,
        line,
        rule: 'layout/no-legacy-vh-panel-cap',
        message: `Selector "${selector}" caps panel height to min(76vh, 50rem); bind full-screen workspaces to flex/100dvh height with container-aware responsive caps.`,
      })
    }
  }

  return violations
}

export function runLayoutGuards(rootDir = SRC_ROOT) {
  const files = collectCssFiles(rootDir)
  const violations = []
  for (const file of files) {
    const rel = relative(WEB_ROOT, file)
    violations.push(...lintCssLayoutSource(rel, readFileSync(file, 'utf8')))
  }
  return { filesChecked: files.length, violations }
}

if (process.argv[1] && fileURLToPath(import.meta.url) === process.argv[1]) {
  const result = runLayoutGuards()
  if (result.violations.length > 0) {
    console.error(`Layout guard check failed (${result.violations.length} violation(s)):`)
    for (const v of result.violations) {
      console.error(`  ${v.file}:${v.line} [${v.rule}] ${v.message}`)
    }
    process.exit(1)
  }
  console.log(`Layout guard check passed (${result.filesChecked} CSS files scanned, 0 violations).`)
}
