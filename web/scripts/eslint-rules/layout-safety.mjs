/**
 * Soha UI Layout Safety ESLint Rules
 *
 * Prevents recurring layout regressions caught in visual reviews:
 * - `no-toolbar-small-controls`: Top-level page toolbars (`*-toolbar`, `*-toolbar__actions`)
 *   must use standard 32px default controls rather than `size="small"` (24px) to stay
 *   visually consistent across all Soha workbenches.
 * - `no-card-wrapped-standalone-table`: Standalone full-chrome `<AdminTable>` instances
 *   (`onRefresh`, `enableDensity`, or `columnSettingPlacement="header"`) must not be wrapped
 *   inside `<Card>` (outside `.soha-detail-card` resource detail views), preventing double
 *   card borders, double header strips, and duplicate refresh buttons.
 * - `standard-page-shell`: Raw `<div|section|main className="soha-*-page">` workspace roots
 *   must include `.soha-page` (or use `ManagementDataPage`) so spacing and right-pane styles
 *   stay globally consistent across Soha.
 */

const TOOLBAR_CLASS_RE =
  /(?:^|\s)soha-(?:admin-table|space-map|assistant-preview|page|management|list|portal|catalog|network-access)-toolbar(?:__actions)?(?:\s|$)/
const TOOLBAR_COMPONENT_TAGS = new Set(['ManagementTableToolbar'])
const OVERLAY_BOUNDARY_TAGS = new Set(['Modal', 'Drawer', 'Popover'])
const CONTROL_TAGS = new Set(['Button', 'Input', 'Select', 'DatePicker', 'Cascader', 'TreeSelect'])
const RAW_PAGE_CONTAINER_TAGS = new Set(['div', 'section', 'main'])
const CUSTOM_PAGE_CLASS_RE = /^soha-[a-z0-9-]+-page$/
const ALLOWED_STANDALONE_PAGE_CLASSES = new Set([
  'soha-login-page',
  'soha-browser-handoff-page',
  'soha-cli-device-page',
  'soha-ai-workbench-page',
  'soha-space-map-page',
  'soha-proxy-page',
  'soha-server-proxy-page',
  'soha-identity-app-hosting-page',
])

function getStaticClassName(openingElement) {
  if (!openingElement?.attributes) return ''
  for (const attr of openingElement.attributes) {
    if (attr.type !== 'JSXAttribute' || attr.name?.name !== 'className' || !attr.value) continue
    if (attr.value.type === 'Literal' && typeof attr.value.value === 'string') {
      return attr.value.value
    }
    if (
      attr.value.type === 'JSXExpressionContainer' &&
      attr.value.expression.type === 'Literal' &&
      typeof attr.value.expression.value === 'string'
    ) {
      return attr.value.expression.value
    }
    if (
      attr.value.type === 'JSXExpressionContainer' &&
      attr.value.expression.type === 'TemplateLiteral' &&
      attr.value.expression.expressions.length === 0
    ) {
      return attr.value.expression.quasis[0]?.value?.cooked ?? ''
    }
  }
  return ''
}

function getJSXTagName(nameNode) {
  if (!nameNode) return ''
  if (nameNode.type === 'JSXIdentifier') return nameNode.name
  if (nameNode.type === 'JSXMemberExpression') {
    return `${getJSXTagName(nameNode.object)}.${getJSXTagName(nameNode.property)}`
  }
  return ''
}

function getJSXAttr(openingElement, name) {
  return (openingElement?.attributes ?? []).find(
    (attr) => attr.type === 'JSXAttribute' && attr.name?.name === name,
  )
}

function getStaticAttributeString(attr) {
  if (!attr?.value) return null
  if (attr.value.type === 'Literal' && typeof attr.value.value === 'string') {
    return attr.value.value
  }
  if (attr.value.type !== 'JSXExpressionContainer') return null
  const expression = attr.value.expression
  if (expression.type === 'Literal' && typeof expression.value === 'string') {
    return expression.value
  }
  if (expression.type === 'TemplateLiteral' && expression.expressions.length === 0) {
    return expression.quasis[0]?.value?.cooked ?? null
  }
  return null
}

function isFalseLiteralAttr(openingElement, name) {
  const attr = getJSXAttr(openingElement, name)
  return (
    attr?.value?.type === 'JSXExpressionContainer' &&
    attr.value.expression.type === 'Literal' &&
    attr.value.expression.value === false
  )
}

function hasStandaloneTableChrome(openingElement) {
  const densityAttr = getJSXAttr(openingElement, 'enableDensity')
  if (densityAttr) {
    if (!densityAttr.value) return true
    if (
      densityAttr.value.type === 'JSXExpressionContainer' &&
      densityAttr.value.expression.type === 'Literal' &&
      densityAttr.value.expression.value === true
    ) {
      return true
    }
  }
  const colSettingAttr = getJSXAttr(openingElement, 'columnSettingPlacement')
  if (getStaticAttributeString(colSettingAttr) === 'header') return true
  const shellAttr = getJSXAttr(openingElement, 'shellClassName')
  if (getStaticAttributeString(shellAttr)?.includes('soha-management-table-shell')) {
    return true
  }
  if (
    getJSXAttr(openingElement, 'onRefresh') &&
    !(
      isFalseLiteralAttr(openingElement, 'pagination') &&
      isFalseLiteralAttr(openingElement, 'enableColumnSelection')
    )
  ) {
    return true
  }
  return false
}

function findWrappingCardAncestor(node) {
  let current = node.parent
  let depth = 0
  while (current && depth < 6) {
    if (current.type === 'JSXElement') {
      const tag = getJSXTagName(current.openingElement?.name)
      if (tag === 'Drawer' || tag === 'Modal') return null
      if (tag === 'Card') return current
      depth += 1
    }
    current = current.parent
  }
  return null
}

function hasPrimaryToolbarAncestor(node) {
  let current = node.parent
  let depth = 0
  while (current && depth < 10) {
    if (current.type === 'JSXElement') {
      const tag = getJSXTagName(current.openingElement?.name)
      if (OVERLAY_BOUNDARY_TAGS.has(tag)) return false
      if (TOOLBAR_COMPONENT_TAGS.has(tag)) return true
      const cls = getStaticClassName(current.openingElement)
      if (cls && TOOLBAR_CLASS_RE.test(cls) && !cls.includes('drawbar')) {
        return true
      }
      depth += 1
    }
    current = current.parent
  }
  return false
}

export const noToolbarSmallControlsRule = {
  meta: {
    type: 'problem',
    docs: {
      description:
        'Disallow size="small" on primary page toolbar controls so top toolbars maintain Soha standard 32px control height.',
    },
    schema: [],
  },
  create(context) {
    return {
      JSXOpeningElement(node) {
        const tag = getJSXTagName(node.name)
        const baseTag = tag.split('.')[0]
        if (!CONTROL_TAGS.has(baseTag)) return

        const sizeAttr = node.attributes.find(
          (attr) =>
            attr.type === 'JSXAttribute' &&
            attr.name?.name === 'size' &&
            getStaticAttributeString(attr) === 'small',
        )
        if (!sizeAttr) return

        if (hasPrimaryToolbarAncestor(node)) {
          context.report({
            node: sizeAttr,
            message:
              'Avoid size="small" (24px) inside primary page toolbars; use standard 32px controls so toolbar height stays consistent across Soha pages.',
          })
        }
      },
    }
  },
}

export const noCardWrappedStandaloneTableRule = {
  meta: {
    type: 'problem',
    docs: {
      description:
        'Disallow wrapping a standalone full-toolbar AdminTable/SettingsAdminTable inside Card outside detail views.',
    },
    schema: [],
  },
  create(context) {
    return {
      JSXOpeningElement(node) {
        const tag = getJSXTagName(node.name)
        if (tag !== 'AdminTable' && tag !== 'SettingsAdminTable') return
        if (!hasStandaloneTableChrome(node)) return

        const cardAncestor = findWrappingCardAncestor(node)
        if (!cardAncestor) return
        const cardClass = getStaticClassName(cardAncestor.openingElement)
        if (cardClass.split(/\s+/).includes('soha-detail-card')) return

        context.report({
          node,
          message:
            'Do not wrap a standalone full-toolbar AdminTable (onRefresh / enableDensity / columnSettingPlacement="header") inside <Card>; render it directly with ManagementDataPage, SettingsAdminTable, or shellClassName="soha-management-table-shell" to avoid double borders and duplicate refresh controls.',
        })
      },
    }
  },
}

export const standardPageShellRule = {
  meta: {
    type: 'problem',
    docs: {
      description:
        'Require raw HTML soha-*-page workspace root elements to include the shared soha-page class (or use ManagementDataPage).',
    },
    schema: [],
  },
  create(context) {
    return {
      JSXOpeningElement(node) {
        const tag = getJSXTagName(node.name)
        if (!RAW_PAGE_CONTAINER_TAGS.has(tag)) return
        const cls = getStaticClassName(node)
        if (!cls) return
        const tokens = cls.split(/\s+/).filter(Boolean)
        if (tokens.includes('soha-page')) return
        const customPageToken = tokens.find(
          (token) =>
            CUSTOM_PAGE_CLASS_RE.test(token) && !ALLOWED_STANDALONE_PAGE_CLASSES.has(token),
        )
        if (!customPageToken) return

        context.report({
          node,
          message: `Workspace page root "${customPageToken}" must include the shared "soha-page" class (or use ManagementDataPage) so page spacing and workbench styling stay globally consistent.`,
        })
      },
    }
  },
}
