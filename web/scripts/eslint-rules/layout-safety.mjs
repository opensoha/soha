/**
 * Soha UI Layout Safety ESLint Rules
 *
 * Prevents recurring layout regressions caught in visual reviews:
 * - `no-toolbar-small-controls`: Top-level page toolbars (`*-toolbar`, `*-toolbar__actions`)
 *   must use standard 32px default controls rather than `size="small"` (24px) to stay
 *   visually consistent across all Soha workbenches.
 */

const TOOLBAR_CLASS_RE =
  /(?:^|\s)soha-(?:admin-table|space-map|assistant-preview|page|management|list|portal|catalog|network-access)-toolbar(?:__actions)?(?:\s|$)/
const CONTROL_TAGS = new Set(['Button', 'Input', 'Select', 'DatePicker', 'Cascader', 'TreeSelect'])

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

function hasPrimaryToolbarAncestor(node) {
  let current = node.parent
  let depth = 0
  while (current && depth < 10) {
    if (current.type === 'JSXElement') {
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
            attr.value?.type === 'Literal' &&
            attr.value.value === 'small',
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
