const DECO_CLASS_RE =
  /\bsoha-[a-z0-9-]*(?:masthead|subaccent|page-header|page-subtitle|page-description|page-desc|page__eyebrow|page-eyebrow|editorial-eyebrow)\b/
const CUSTOM_PAGE_HEADER_CLASS_RE = /\bsoha-[a-z0-9-]+-page(?:__header|-header)\b/
const DETAIL_PAGE_CONTEXT_RE =
  /\bsoha-[a-z0-9-]*(?:detail|hero|identity|summary|toolbar|auth|cli-device|login|portal)\b/
const HEADING_TAGS = new Set(['h1', 'h2', 'h3', 'h4', 'Title', 'Typography.Title'])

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

function hasClassToken(className, token) {
  return className.split(/\s+/).includes(token)
}

function isDecorativeClass(className) {
  return DECO_CLASS_RE.test(className) && !DETAIL_PAGE_CONTEXT_RE.test(className)
}

function isDetailPageHeaderContext(className) {
  return DETAIL_PAGE_CONTEXT_RE.test(className)
}

function containsVisibleHeading(node) {
  if (!node) return false
  if (node.type === 'JSXElement') {
    const tag = getJSXTagName(node.openingElement?.name)
    if (HEADING_TAGS.has(tag)) {
      const cls = getStaticClassName(node.openingElement)
      if (!/sr-only/i.test(cls)) return true
    }
    return (node.children ?? []).some(containsVisibleHeading)
  }
  if (node.type === 'JSXFragment') {
    return (node.children ?? []).some(containsVisibleHeading)
  }
  if (node.type === 'JSXExpressionContainer') {
    return containsVisibleHeading(node.expression)
  }
  if (node.type === 'ConditionalExpression') {
    return containsVisibleHeading(node.consequent) || containsVisibleHeading(node.alternate)
  }
  if (node.type === 'LogicalExpression') {
    return containsVisibleHeading(node.left) || containsVisibleHeading(node.right)
  }
  return false
}

function hasHelpOverlayAncestor(node) {
  let current = node.parent
  while (current) {
    if (current.type === 'JSXElement' && current.openingElement.name.type === 'JSXIdentifier') {
      const tag = current.openingElement.name.name
      if (tag === 'Tooltip' || tag === 'Popover') return true
      if (
        tag === 'ManagementIconButton' &&
        current.openingElement.attributes.some(
          (attr) => attr.type === 'JSXAttribute' && attr.name?.name === 'tooltip',
        )
      ) {
        return true
      }
    }
    current = current.parent
  }
  return false
}

export const restrainedExplanatoryCopyRule = {
  meta: {
    type: 'problem',
    docs: {
      description:
        'Keep page/section titles and action menus restrained; omit redundant visible page title headers when navigation breadcrumbs already identify the page.',
    },
    schema: [],
  },
  create(context) {
    return {
      JSXAttribute(node) {
        const attrName = node.name?.name
        if (
          attrName === 'className' &&
          node.value?.type === 'Literal' &&
          typeof node.value.value === 'string' &&
          isDecorativeClass(node.value.value)
        ) {
          context.report({
            node,
            message:
              'Avoid decorative title mastheads or inline subtitle annotations; keep headings restrained and place optional context behind a ? (QuestionCircleOutlined) trigger.',
          })
        }

        if (
          (attrName === 'subtitle' || attrName === 'description') &&
          node.parent?.type === 'JSXOpeningElement' &&
          node.parent.name?.type === 'JSXIdentifier' &&
          /PageHeader$/.test(node.parent.name.name)
        ) {
          context.report({
            node,
            message:
              'Do not attach inline subtitle/description commentary to page headers; use a ? (QuestionCircleOutlined) Tooltip or Popover when extra explanation is necessary.',
          })
        }
      },

      JSXElement(node) {
        const tag = getJSXTagName(node.openingElement?.name)
        if (tag !== 'header' && tag !== 'div' && tag !== 'section') return
        const headerClass = getStaticClassName(node.openingElement)
        if (isDetailPageHeaderContext(headerClass)) return

        const isDirectSohaPageHeader =
          tag === 'header' &&
          node.parent?.type === 'JSXElement' &&
          hasClassToken(getStaticClassName(node.parent.openingElement), 'soha-page')
        const isCustomPageHeaderContainer = CUSTOM_PAGE_HEADER_CLASS_RE.test(headerClass)

        if (!isDirectSohaPageHeader && !isCustomPageHeaderContainer) return
        if (isDecorativeClass(headerClass)) return
        if (containsVisibleHeading(node)) {
          context.report({
            node: node.openingElement,
            message: isDirectSohaPageHeader
              ? 'Do not render a redundant visible <header> title banner inside a .soha-page collection view; navigation breadcrumbs already identify the page. Use an sr-only <h1> or a resource detail identity header.'
              : 'Do not render a redundant visible page title header banner inside a management view; navigation breadcrumbs already identify the page. Use an sr-only <h1> or a resource detail identity header.',
          })
        }
      },

      JSXOpeningElement(node) {
        if (
          node.name.type === 'JSXIdentifier' &&
          node.name.name === 'InfoCircleOutlined' &&
          hasHelpOverlayAncestor(node)
        ) {
          context.report({
            node,
            message:
              'Use QuestionCircleOutlined (?) instead of InfoCircleOutlined (i) for inline help/explanation Tooltip and Popover triggers.',
          })
        }
      },

      Property(node) {
        const keyName =
          node.key.type === 'Identifier'
            ? node.key.name
            : node.key.type === 'Literal'
              ? node.key.value
              : null
        if (
          keyName === 'label' &&
          node.value.type === 'CallExpression' &&
          node.value.callee.type === 'Identifier' &&
          node.value.callee.name === 'actionLabel'
        ) {
          context.report({
            node: node.value,
            message:
              'Keep enabled menu item labels concise; only wrap with actionLabel(..., reason) inside a disabled/blocked conditional branch.',
          })
        }
      },
    }
  },
}
