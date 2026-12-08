/**
 * Soha UI Table Cell Format ESLint Rule (`soha-ui/table-cell-format`)
 *
 * Prevents recurring formatting bugs inside table cells:
 * 1. Vertical `<Space orientation="vertical">` stacks in table columns must not
 *    center-align stacked cell text (`align="center"`).
 * 2. Vertical `<Space>` in table columns must use Antd v6 `orientation="vertical"`
 *    instead of deprecated `direction="vertical"`.
 * 3. Dynamic `<Text>` / `<Typography.Text>` lines inside a vertical `<Space>` in a
 *    table column must enable `ellipsis` (e.g. `ellipsis={{ tooltip: true }}`) or
 *    render `<TableCellText />` so long IDs/UUIDs/names truncate cleanly instead of
 *    clipping mid-character across fixed-width table cells.
 */

function getPropertyKeyName(prop) {
  if (!prop || prop.type !== 'Property') return null
  if (prop.key.type === 'Identifier') return prop.key.name
  if (prop.key.type === 'Literal') return String(prop.key.value)
  return null
}

function unwrapExpression(node) {
  let current = node
  while (
    current &&
    (current.type === 'TSAsExpression' ||
      current.type === 'TSTypeAssertion' ||
      current.type === 'TSSatisfiesExpression')
  ) {
    current = current.expression
  }
  return current
}

function getJSXTagName(nameNode) {
  if (!nameNode) return ''
  if (nameNode.type === 'JSXIdentifier') return nameNode.name
  if (nameNode.type === 'JSXMemberExpression') {
    return `${getJSXTagName(nameNode.object)}.${getJSXTagName(nameNode.property)}`
  }
  return ''
}

function getAttr(openingElement, name) {
  if (!openingElement?.attributes) return null
  return (
    openingElement.attributes.find(
      (attr) => attr.type === 'JSXAttribute' && attr.name?.name === name,
    ) ?? null
  )
}

function getStaticAttrString(attr) {
  if (!attr || !attr.value) return null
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
  return null
}

function getOpeningElementInsertionNode(openingElement) {
  return (
    openingElement.typeArguments ?? openingElement.typeParameters ?? openingElement.name
  )
}

function getRenderFunction(prop) {
  if (getPropertyKeyName(prop) !== 'render') return null
  const value = unwrapExpression(prop.value)
  return value?.type === 'ArrowFunctionExpression' || value?.type === 'FunctionExpression'
    ? value
    : null
}

function isTableColumnObject(node) {
  if (!node || node.type !== 'ObjectExpression') return null
  let hasColumnMarker = false
  let renderFn = null

  for (const prop of node.properties) {
    if (prop.type === 'SpreadElement') {
      const arg = unwrapExpression(prop.argument)
      if (
        arg?.type === 'MemberExpression' &&
        arg.object?.type === 'Identifier' &&
        arg.object.name === 'tableColumnPresets'
      ) {
        hasColumnMarker = true
      }
      continue
    }
    const keyName = getPropertyKeyName(prop)
    if (keyName === 'title' || keyName === 'dataIndex' || keyName === 'key') {
      hasColumnMarker = true
    } else if (keyName === 'render') {
      renderFn = getRenderFunction(prop)
    }
  }

  return hasColumnMarker && renderFn ? renderFn : null
}

function isVerticalSpaceElement(jsxEl) {
  if (!jsxEl || jsxEl.type !== 'JSXElement') return false
  const tag = getJSXTagName(jsxEl.openingElement.name)
  if (tag !== 'Space') return false
  const orientation = getStaticAttrString(getAttr(jsxEl.openingElement, 'orientation'))
  const direction = getStaticAttrString(getAttr(jsxEl.openingElement, 'direction'))
  return orientation === 'vertical' || direction === 'vertical'
}

function isTextElement(jsxEl) {
  if (!jsxEl || jsxEl.type !== 'JSXElement') return false
  const tag = getJSXTagName(jsxEl.openingElement.name)
  return tag === 'Text' || tag === 'Typography.Text'
}

function hasDynamicTextContent(jsxEl) {
  return jsxEl.children.some((child) => {
    if (child.type !== 'JSXExpressionContainer') return false
    if (child.expression.type === 'JSXEmptyExpression') return false
    if (child.expression.type === 'Literal' && typeof child.expression.value === 'string') {
      return false
    }
    return true
  })
}

function containsTableCellText(jsxEl) {
  const stack = [...(jsxEl.children ?? [])]
  while (stack.length > 0) {
    const child = stack.pop()
    if (!child || typeof child !== 'object') continue
    if (child.type === 'JSXElement') {
      const tag = getJSXTagName(child.openingElement.name)
      if (tag === 'TableCellText' || tag === 'TableCellLink') return true
      stack.push(...child.children)
    } else if (child.type === 'JSXExpressionContainer') {
      walkExprForJSX(child.expression, stack)
    }
  }
  return false
}

function walkExprForJSX(node, out) {
  if (!node || typeof node !== 'object') return
  if (node.type === 'JSXElement') {
    out.push(node)
    return
  }
  for (const key of Object.keys(node)) {
    if (key === 'parent' || key === 'loc' || key === 'range') continue
    const val = node[key]
    if (Array.isArray(val)) {
      for (const item of val) walkExprForJSX(item, out)
    } else if (val && typeof val === 'object' && val.type) {
      walkExprForJSX(val, out)
    }
  }
}

function hasTooltipAncestorWithin(node, stopNode) {
  let current = node.parent
  while (current && current !== stopNode) {
    if (current.type === 'JSXElement' && getJSXTagName(current.openingElement.name) === 'Tooltip') {
      return true
    }
    current = current.parent
  }
  return false
}

function collectDirectCalls(fnNode, calledNames) {
  const stack = [fnNode.body]
  while (stack.length > 0) {
    const node = stack.pop()
    if (!node || typeof node !== 'object') continue
    if (node.type === 'CallExpression' && node.callee?.type === 'Identifier') {
      calledNames.add(node.callee.name)
    }
    for (const key of Object.keys(node)) {
      if (key === 'parent' || key === 'loc' || key === 'range') continue
      const val = node[key]
      if (Array.isArray(val)) {
        for (const item of val) {
          if (item && typeof item === 'object' && item.type) stack.push(item)
        }
      } else if (val && typeof val === 'object' && val.type) {
        stack.push(val)
      }
    }
  }
}

function inspectCellSubtree(rootNode, context) {
  const visitedSpaces = new Set()

  function inspectVerticalSpace(spaceNode) {
    if (visitedSpaces.has(spaceNode)) return
    visitedSpaces.add(spaceNode)

    const dirAttr = getAttr(spaceNode.openingElement, 'direction')
    if (dirAttr && getStaticAttrString(dirAttr) === 'vertical') {
      context.report({
        node: dirAttr,
        message:
          'Use orientation="vertical" instead of deprecated direction="vertical" on <Space> inside table cells.',
        fix: getAttr(spaceNode.openingElement, 'orientation')
          ? undefined
          : (fixer) => fixer.replaceText(dirAttr.name, 'orientation'),
      })
    }

    const alignAttr = getAttr(spaceNode.openingElement, 'align')
    if (alignAttr && getStaticAttrString(alignAttr) === 'center') {
      context.report({
        node: alignAttr,
        message:
          'Do not center-align vertical <Space> content inside a table cell; keep stacked cell text left-aligned.',
      })
    }

    // Walk descendants inside this vertical Space to check dynamic <Text> elements
    const stack = [...spaceNode.children]
    while (stack.length > 0) {
      const node = stack.pop()
      if (!node || typeof node !== 'object') continue
      if (node.type === 'JSXElement') {
        if (isTextElement(node)) {
          const ellipsisAttr = getAttr(node.openingElement, 'ellipsis')
          const hasExplicitEllipsis =
            Boolean(ellipsisAttr) &&
            !(
              ellipsisAttr.value?.type === 'JSXExpressionContainer' &&
              ellipsisAttr.value.expression.type === 'Literal' &&
              ellipsisAttr.value.expression.value === false
            )
          if (
            !hasExplicitEllipsis &&
            hasDynamicTextContent(node) &&
            !containsTableCellText(node) &&
            !hasTooltipAncestorWithin(node, spaceNode)
          ) {
            context.report({
              node: node.openingElement,
              message:
                'Dynamic <Text> inside a vertical table cell <Space> must set ellipsis (e.g. ellipsis={{ tooltip: true }}) or use <TableCellText /> so long IDs/names truncate with a tooltip instead of clipping.',
              fix: ellipsisAttr
                ? undefined
                : (fixer) =>
                    fixer.insertTextAfter(
                      getOpeningElementInsertionNode(node.openingElement),
                      ' ellipsis={{ tooltip: true }}',
                    ),
            })
          }
          continue
        }
        // Don't descend into nested Popover/Modal/Drawer overlays
        const tag = getJSXTagName(node.openingElement.name)
        if (tag === 'Modal' || tag === 'Drawer' || tag === 'Popover') continue
        for (const child of node.children) stack.push(child)
      } else if (node.type === 'JSXExpressionContainer') {
        walkExprForJSX(node.expression, stack)
      }
    }
  }

  const stack = [rootNode]
  while (stack.length > 0) {
    const node = stack.pop()
    if (!node || typeof node !== 'object') continue
    if (node.type === 'JSXElement') {
      const tag = getJSXTagName(node.openingElement.name)
      if (tag === 'Modal' || tag === 'Drawer' || tag === 'Popover') continue
      if (isVerticalSpaceElement(node)) {
        inspectVerticalSpace(node)
      }
    }
    for (const key of Object.keys(node)) {
      if (key === 'parent' || key === 'loc' || key === 'range') continue
      const val = node[key]
      if (Array.isArray(val)) {
        for (const item of val) {
          if (item && typeof item === 'object' && item.type) stack.push(item)
        }
      } else if (val && typeof val === 'object' && val.type) {
        stack.push(val)
      }
    }
  }
}

export const tableCellFormatRule = {
  meta: {
    type: 'problem',
    fixable: 'code',
    docs: {
      description:
        'Enforce left-aligned vertical table cell stacks and explicit ellipsis/TableCellText on dynamic text lines inside vertical table cells.',
    },
    schema: [],
  },
  create(context) {
    const columnRenderFns = []
    const localFunctions = new Map()

    return {
      FunctionDeclaration(node) {
        if (node.id?.name) {
          localFunctions.set(node.id.name, node)
        }
      },
      VariableDeclarator(node) {
        if (node.id?.type === 'Identifier' && node.init) {
          const val = unwrapExpression(node.init)
          if (val?.type === 'ArrowFunctionExpression' || val?.type === 'FunctionExpression') {
            localFunctions.set(node.id.name, val)
          }
        }
      },
      ObjectExpression(node) {
        const renderFn = isTableColumnObject(node)
        if (renderFn) {
          columnRenderFns.push(renderFn)
        }
      },
      'Program:exit'() {
        const helperNames = new Set()
        for (const fn of columnRenderFns) {
          inspectCellSubtree(fn.body, context)
          collectDirectCalls(fn, helperNames)
        }
        // Inspect single-file cell renderer helpers invoked by table columns (one hop)
        const inspectedHelpers = new Set()
        for (const name of helperNames) {
          if (inspectedHelpers.has(name)) continue
          const helperFn = localFunctions.get(name)
          if (!helperFn) continue
          inspectedHelpers.add(name)
          inspectCellSubtree(helperFn.body, context)
        }
      },
    }
  },
}
