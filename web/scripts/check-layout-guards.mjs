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
 * 4. Mismatched desktop bottom inset between `.soha-sider` and `.soha-workspace-body`
 *    (causes right-side full-height cards / drawers to misalign with the dual-rail sidebar bottom).
 * 5. Non-zero padding on `.soha-content:has(...is-embedded...)` inside `.soha-workspace-body`
 *    (causes double outer inset that lifts embedded panels above the dual-rail sidebar bottom).
 * 6. Missing `[data-workbench='ai']` in global list/query normalization blocks that target
 *    `[data-workbench='platform']` and `[data-workbench='compute']`.
 * 7. Loose `.soha-gateway-inline-summary` strips detached above tables instead of `AdminTable.title`.
 * 8. `align-items: center` on `.ant-space` inside `.soha-admin-table` / `.ant-table` without
 *    excluding `.ant-space-vertical` (horizontally centers stacked table cell text!).
 * 9. `--soha-font-serif` used on `.soha-admin-table-header*` or management list headings
 *    (causes jarring Songti/Serif vs Antd Sans-serif table header mismatches).
 * 10. Hardcoded `calc(100dvh - Npx)` / `calc(100vh - Npx)` viewport offsets on full-height
 *    overview/workspace shells instead of flex height inheritance from `.soha-content`
 *    (causes right-side cards to drift out of alignment with the dual-rail sidebar bottom).
 * 11. Non-zero bottom margin on `.soha-resource-tabs > .ant-tabs-nav` (stacks on top of
 *    `.ant-tabs-content-holder { padding-top: 12px }` and creates oversized double gaps
 *    above query cards).
 * 12. `.ant-table-tbody > tr > td` data-cell alignment/nowrap rules without excluding
 *    `:not(.ant-table-placeholder)` (pushes empty-state text left-aligned or clips it).
 * 13. Non-zero physical `border` on `.soha-admin-table-shell.is-panel ... tr.ant-table-placeholder > td`
 *    (adds +2px onto Antd's inline-width `.ant-table-expanded-row-fixed`, causing horizontal overflow
 *    and clipping the right border radius; use `border: 0` + inset `box-shadow` instead).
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

function extractBottomPadding(body) {
  let bottom = null
  const declRe = /(?:^|;)\s*(padding(?:-bottom|-block(?:-end)?)?)\s*:\s*([^;]+)/gi
  let m
  while ((m = declRe.exec(body)) !== null) {
    const prop = m[1].toLowerCase()
    const raw = m[2].replace(/!important/gi, '').trim()
    const tokens = raw.split(/\s+/).filter(Boolean)
    if (prop === 'padding-bottom' || prop === 'padding-block-end') {
      bottom = tokens[0] ?? null
    } else if (prop === 'padding-block') {
      bottom = tokens[1] ?? tokens[0] ?? null
    } else if (prop === 'padding') {
      if (tokens.length === 1) bottom = tokens[0]
      else if (tokens.length === 2) bottom = tokens[0]
      else if (tokens.length === 3) bottom = tokens[2]
      else if (tokens.length >= 4) bottom = tokens[2]
    }
  }
  return bottom
}

function extractBottomMargin(body) {
  let bottom = null
  const declRe = /(?:^|;)\s*(margin(?:-bottom|-block(?:-end)?)?)\s*:\s*([^;]+)/gi
  let m
  while ((m = declRe.exec(body)) !== null) {
    const prop = m[1].toLowerCase()
    const raw = m[2].replace(/!important/gi, '').trim()
    const tokens = raw.split(/\s+/).filter(Boolean)
    if (prop === 'margin-bottom' || prop === 'margin-block-end') {
      bottom = tokens[0] ?? null
    } else if (prop === 'margin-block') {
      bottom = tokens[1] ?? tokens[0] ?? null
    } else if (prop === 'margin') {
      if (tokens.length === 1) bottom = tokens[0]
      else if (tokens.length === 2) bottom = tokens[0]
      else if (tokens.length === 3) bottom = tokens[2]
      else if (tokens.length >= 4) bottom = tokens[2]
    }
  }
  return bottom
}

function isZeroLength(value) {
  return /^0(?:px|rem|em|%)?$/i.test(value.trim())
}

function hasNonZeroPadding(body) {
  const declRe = /(?:^|;)\s*padding(?:-[a-z-]+)?\s*:\s*([^;]+)/gi
  let m
  while ((m = declRe.exec(body)) !== null) {
    const tokens = m[1]
      .replace(/!important/gi, '')
      .trim()
      .split(/\s+/)
      .filter(Boolean)
    if (tokens.some((token) => !isZeroLength(token))) return true
  }
  return false
}

function hasNonZeroPhysicalBorder(body) {
  const declRe =
    /(?:^|;)\s*(border(?:-(?:left|right|top|bottom|inline(?:-(?:start|end))?|block(?:-(?:start|end))?))?(?:-width)?)\s*:\s*([^;]+)/gi
  let m
  while ((m = declRe.exec(body)) !== null) {
    const prop = m[1].toLowerCase()
    const val = m[2]
      .replace(/!important/gi, '')
      .trim()
      .toLowerCase()
    if (!val || val === 'none' || val === 'hidden') continue
    const tokens = val.split(/\s+/).filter(Boolean)
    if (prop.endsWith('-width')) {
      if (tokens.some((token) => !isZeroLength(token))) return true
      continue
    }
    if (tokens.includes('none') || tokens.includes('hidden')) continue
    const widthToken = tokens.find((token) => /^-?(?:\d+(?:\.\d+)?|\.\d+)(?:px|rem|em|%)?$/i.test(token))
    if (widthToken !== undefined && isZeroLength(widthToken)) continue
    return true
  }
  return false
}

function stripAtRuleBlocks(css) {
  let out = ''
  let i = 0
  while (i < css.length) {
    if (css[i] === '@') {
      const brace = css.indexOf('{', i)
      const semi = css.indexOf(';', i)
      if (semi !== -1 && (brace === -1 || semi < brace)) {
        out += css.slice(i, semi + 1).replace(/[^\n]/g, ' ')
        i = semi + 1
        continue
      }
      if (brace !== -1) {
        let depth = 0
        let j = brace
        while (j < css.length) {
          if (css[j] === '{') depth += 1
          else if (css[j] === '}') {
            depth -= 1
            if (depth === 0) {
              j += 1
              break
            }
          }
          j += 1
        }
        out += css.slice(i, j).replace(/[^\n]/g, ' ')
        i = j
        continue
      }
    }
    out += css[i]
    i += 1
  }
  return out
}

function splitSelectorGroups(selector) {
  const groups = []
  let start = 0
  let depth = 0
  let quote = null
  for (let index = 0; index < selector.length; index += 1) {
    const char = selector[index]
    if (quote) {
      if (char === '\\') index += 1
      else if (char === quote) quote = null
    } else if (char === '"' || char === "'") {
      quote = char
    } else if (char === '(' || char === '[') {
      depth += 1
    } else if (char === ')' || char === ']') {
      depth = Math.max(0, depth - 1)
    } else if (char === ',' && depth === 0) {
      groups.push(selector.slice(start, index).trim())
      start = index + 1
    }
  }
  groups.push(selector.slice(start).trim())
  return groups.filter(Boolean)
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

    // Rule 5: Prevent double outer inset on full-height embedded/overview/canvas .soha-content panels
    if (
      /\.soha-content:has\([^)]*(?:\.is-embedded|\.is-full-spatial-dashboard|\.soha-floating-split-page|\.soha-space-map-page|\.soha-assistant-preview)[^)]*\)/.test(
        selector,
      ) &&
      hasNonZeroPadding(body)
    ) {
      violations.push({
        file: filePath,
        line,
        rule: 'layout/no-embedded-content-double-inset',
        message: `Selector "${selector}" adds non-zero padding inside .soha-workspace-body; keep padding: 0 so full-height cards stay flush with the dual-rail sidebar bottom and topbar edges.`,
      })
    }

    // Rule 6: Keep [data-workbench='ai'] and [data-workbench='security'] registered in global table/query normalization blocks
    if (
      /\[data-workbench=['"]platform['"]\]/.test(selector) &&
      /\[data-workbench=['"]compute['"]\]/.test(selector) &&
      !/\[data-workbench=['"]ai['"]\]/.test(selector)
    ) {
      violations.push({
        file: filePath,
        line,
        rule: 'layout/ai-workbench-list-normalization',
        message: `Selector "${selector}" normalizes Platform and Compute workbenches without [data-workbench='ai']; include [data-workbench='ai'] so AI Workbench shares global list and query chrome.`,
      })
    }

    if (
      /\[data-workbench=['"]settings['"]\]/.test(selector) &&
      /\[data-workbench=['"]ai['"]\]/.test(selector) &&
      !/\[data-workbench=['"]security['"]\]/.test(selector)
    ) {
      violations.push({
        file: filePath,
        line,
        rule: 'layout/security-workbench-list-normalization',
        message: `Selector "${selector}" normalizes Settings and AI workbenches without [data-workbench='security']; include [data-workbench='security'] so Internal Workbench shares global 32px list and query chrome.`,
      })
    }

    if (
      /\[data-workbench=['"]settings['"]\]/.test(selector) &&
      /\[data-workbench=['"]security['"]\]/.test(selector) &&
      !/\[data-workbench=['"]home['"]\]/.test(selector)
    ) {
      violations.push({
        file: filePath,
        line,
        rule: 'layout/home-workbench-list-normalization',
        message: `Selector "${selector}" normalizes Settings and Security workbenches without [data-workbench='home']; include [data-workbench='home'] so Portal shares global 32px list and query chrome.`,
      })
    }

    if (
      /\[data-workbench=['"]home['"]\]/.test(selector) &&
      /\[data-workbench=['"]settings['"]\]/.test(selector) &&
      !/\[data-workbench=['"]space['"]\]/.test(selector)
    ) {
      violations.push({
        file: filePath,
        line,
        rule: 'layout/space-workbench-list-normalization',
        message: `Selector "${selector}" normalizes Home and Settings workbenches without [data-workbench='space']; include [data-workbench='space'] so Space Workbench shares global 32px list and query chrome.`,
      })
    }

    if (
      /\[data-workbench=['"]home['"]\]/.test(selector) &&
      /\[data-workbench=['"]space['"]\]/.test(selector) &&
      !/\[data-workbench=['"]asset['"]\]/.test(selector)
    ) {
      violations.push({
        file: filePath,
        line,
        rule: 'layout/asset-workbench-list-normalization',
        message: `Selector "${selector}" normalizes Home and Space workbenches without [data-workbench='asset']; include [data-workbench='asset'] so Asset Workbench shares global 32px list and query chrome.`,
      })
    }

    // Rule 7: Reject detached inline summary strips outside AdminTable headers
    if (/\.soha-gateway-inline-summary\b/.test(selector)) {
      violations.push({
        file: filePath,
        line,
        rule: 'layout/no-floating-table-inline-summary',
        message: `Selector "${selector}" styles a detached summary strip outside AdminTable; render collection counts inside AdminTable.title instead.`,
      })
    }

    // Rule 8: Prevent align-items: center on vertical Antd Space inside data table cells
    if (/align-items\s*:\s*center\b/.test(body)) {
      for (const singleSelector of splitSelectorGroups(selector)) {
        if (
          /(?:\.soha-admin-table|\.ant-table)\b/.test(singleSelector) &&
          /\.ant-space(?![a-z0-9_-])/.test(singleSelector) &&
          !/:not\(\.ant-space-vertical\)/.test(singleSelector) &&
          !/\.ant-space-horizontal\b/.test(singleSelector) &&
          !/\.ant-space-item\b/.test(singleSelector) &&
          !/\.ant-table-placeholder\b/.test(singleSelector)
        ) {
          violations.push({
            file: filePath,
            line,
            rule: 'layout/no-table-vertical-space-center',
            message: `Selector "${singleSelector}" sets align-items: center on .ant-space inside a table without excluding .ant-space-vertical; scope to .ant-space:not(.ant-space-vertical) and align .ant-space-vertical to flex-start.`,
          })
        }
      }
    }

    // Rule 9: Ban serif font family inside table headers and management section headings
    if (
      /(?:\.soha-admin-table-header|\.soha-management-table-shell|\.soha-compute-section-heading)\b/.test(
        selector,
      ) &&
      /var\(\s*--soha-font-serif\s*\)/.test(body)
    ) {
      violations.push({
        file: filePath,
        line,
        rule: 'layout/no-serif-in-table-header',
        message: `Selector "${selector}" uses --soha-font-serif in a table header or management section heading; use sans-serif (font-family: inherit, 14px/600) so table headers stay visually consistent across all workbenches.`,
      })
    }

    // Rule 10: Ban hardcoded calc(100dvh|100vh - Npx) offsets on full-height overview & canvas page shells
    if (
      /(?:\.soha-overview-hero-shell|\.soha-overview-hero-card|\.soha-floating-split-page|\.soha-inbox-workspace|\.soha-profile-layout|\.soha-space-map-page|\.soha-assistant-preview|\.soha-ai-workbench-page)\b/.test(
        selector,
      ) &&
      /(?:^|;)\s*(?:min-|max-)?height\s*:\s*[^;]*calc\(\s*100d?vh\s*-/i.test(body)
    ) {
      violations.push({
        file: filePath,
        line,
        rule: 'layout/no-hardcoded-viewport-height-offset',
        message: `Selector "${selector}" hardcodes a calc(100dvh - Npx) height offset; inherit height via flex (flex: 1 1 auto; height/min-height: 100%) from .soha-content so the bottom edge stays flush with the dual-rail sidebar.`,
      })
    }

    // Rule 11: Prevent double vertical spacing between .soha-resource-tabs nav and its content holder
    if (/\.soha-resource-tabs(?:\.ant-tabs)?\s*>\s*\.ant-tabs-nav\b/.test(selector)) {
      const bottomMargin = extractBottomMargin(body)
      if (bottomMargin !== null && !isZeroLength(bottomMargin)) {
        violations.push({
          file: filePath,
          line,
          rule: 'layout/no-resource-tabs-double-gap',
          message: `Selector "${selector}" sets non-zero bottom margin (${bottomMargin}) on .ant-tabs-nav; keep margin-bottom: 0 so .soha-resource-tabs content padding-top (12px) stays the single spacing source matching query-to-table gaps.`,
        })
      }
    }

    // Rule 12: Prevent data-cell alignment/nowrap rules from overriding empty placeholder rows
    if (
      /(?:\.soha-admin-table|\.ant-table)\b/.test(selector) &&
      /\.ant-table-tbody\s*>\s*tr\s*>\s*td\b/.test(selector) &&
      !/:not\(\.ant-table-placeholder\)/.test(selector) &&
      /(?:align-items\s*:\s*flex-start\b|white-space\s*:\s*nowrap\b)/.test(body)
    ) {
      violations.push({
        file: filePath,
        line,
        rule: 'layout/no-table-placeholder-cell-override',
        message: `Selector "${selector}" applies data-cell alignment/nowrap to .ant-table-tbody > tr > td without excluding :not(.ant-table-placeholder); this left-aligns or clips table empty states.`,
      })
    }

    // Rule 13: Ban physical borders on panel table placeholder td (expands sticky expanded-row-fixed width by +2px)
    if (
      /\.soha-admin-table-shell\.is-panel\b/.test(selector) &&
      /tr\.ant-table-placeholder\s*>\s*td\b/.test(selector) &&
      hasNonZeroPhysicalBorder(body)
    ) {
      violations.push({
        file: filePath,
        line,
        rule: 'layout/no-table-placeholder-physical-box',
        message: `Selector "${selector}" sets a physical border on tr.ant-table-placeholder > td inside .soha-admin-table-shell.is-panel; use border: 0 with inset box-shadow so Antd's sticky .ant-table-expanded-row-fixed never overflows the table width by +2px.`,
      })
    }
  }

  // Rule 4: Desktop .soha-workspace-body bottom padding must align with .soha-sider bottom padding
  const topLevelCss = stripAtRuleBlocks(css)
  let siderBottom = null
  let workspaceBottom = null
  let workspaceLine = 1
  const topBlockRe = /([^{}@]+)\{([^{}]+)\}/g
  while ((match = topBlockRe.exec(topLevelCss)) !== null) {
    const selectors = match[1]
      .split(',')
      .map((item) => item.trim())
      .filter(Boolean)
    const body = match[2]
    if (selectors.includes('.soha-sider')) {
      const parsed = extractBottomPadding(body)
      if (parsed !== null) siderBottom = parsed
    }
    if (selectors.includes('.soha-workspace-body')) {
      const parsed = extractBottomPadding(body)
      if (parsed !== null) {
        workspaceBottom = parsed
        workspaceLine = lineNumberAt(topLevelCss, match.index)
      }
    }
  }
  if (siderBottom !== null && workspaceBottom !== null && siderBottom !== workspaceBottom) {
    violations.push({
      file: filePath,
      line: workspaceLine,
      rule: 'layout/workspace-bottom-align-sider',
      message: `.soha-workspace-body bottom padding (${workspaceBottom}) does not match .soha-sider bottom padding (${siderBottom}); align both so right-hand workspace cards sit flush with the dual-rail sidebar bottom.`,
    })
  }

  return violations
}

export function runLayoutGuards(rootDir = SRC_ROOT) {
  const files = collectCssFiles(rootDir)
  const violations = []
  let globalSiderBottom = null
  let globalWorkspaceBottom = null
  let globalWorkspaceFile = ''
  let globalWorkspaceLine = 1
  for (const file of files) {
    const rel = relative(WEB_ROOT, file)
    const rawCss = readFileSync(file, 'utf8')
    const fileViolations = lintCssLayoutSource(rel, rawCss)
    violations.push(...fileViolations)
    const topLevelCss = stripAtRuleBlocks(stripComments(rawCss))
    const topBlockRe = /([^{}@]+)\{([^{}]+)\}/g
    let match
    while ((match = topBlockRe.exec(topLevelCss)) !== null) {
      const selectors = match[1]
        .split(',')
        .map((item) => item.trim())
        .filter(Boolean)
      const body = match[2]
      if (selectors.includes('.soha-sider')) {
        const parsed = extractBottomPadding(body)
        if (parsed !== null) globalSiderBottom = { value: parsed, file: rel }
      }
      if (selectors.includes('.soha-workspace-body')) {
        const parsed = extractBottomPadding(body)
        if (parsed !== null) {
          globalWorkspaceBottom = parsed
          globalWorkspaceFile = rel
          globalWorkspaceLine = lineNumberAt(topLevelCss, match.index)
        }
      }
    }
  }
  if (
    globalSiderBottom !== null &&
    globalWorkspaceBottom !== null &&
    globalSiderBottom.value !== globalWorkspaceBottom &&
    globalSiderBottom.file !== globalWorkspaceFile
  ) {
    violations.push({
      file: globalWorkspaceFile,
      line: globalWorkspaceLine,
      rule: 'layout/workspace-bottom-align-sider',
      message: `.soha-workspace-body bottom padding (${globalWorkspaceBottom}) does not match .soha-sider bottom padding (${globalSiderBottom.value} in ${globalSiderBottom.file}); align both so right-hand workspace cards sit flush with the dual-rail sidebar bottom.`,
    })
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
