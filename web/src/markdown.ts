export type InlineToken =
  | { type: 'text'; text: string }
  | { type: 'code'; text: string }
  | { type: 'strong'; text: string }
  | { type: 'link'; text: string; href: string }

export type MarkdownBlock =
  | { type: 'heading'; level: number; text: string; id: string }
  | { type: 'paragraph'; text: string }
  | { type: 'list'; ordered: boolean; items: string[] }
  | { type: 'table'; headers: string[]; rows: string[][] }
  | { type: 'quote'; text: string }
  | { type: 'code'; text: string }
  | { type: 'image'; alt: string; src: string }

const inlinePattern = /(`[^`]+`|\*\*[^*]+\*\*|\[[^\]]+\]\([^)]+\))/g
const imagePattern = /^!\[([^\]]*)\]\(([^)\s]+)\)$/

export function inlineTokens(text: string): InlineToken[] {
  const tokens: InlineToken[] = []
  let cursor = 0
  for (const match of text.matchAll(inlinePattern)) {
    const index = match.index ?? 0
    if (index > cursor) tokens.push({ type: 'text', text: text.slice(cursor, index) })
    const value = match[0]
    if (value.startsWith('`')) {
      tokens.push({ type: 'code', text: value.slice(1, -1) })
    } else if (value.startsWith('**')) {
      tokens.push({ type: 'strong', text: value.slice(2, -2) })
    } else {
      const link = /^\[([^\]]+)\]\(([^)]+)\)$/.exec(value)
      if (link) tokens.push({ type: 'link', text: link[1], href: link[2] })
    }
    cursor = index + value.length
  }
  if (cursor < text.length) tokens.push({ type: 'text', text: text.slice(cursor) })
  return tokens
}

function tableCells(line: string) {
  return line.trim().replace(/^\|/, '').replace(/\|$/, '').split('|').map((cell) => cell.trim())
}

function isTableDivider(line: string) {
  return /^\s*\|?\s*:?-{3,}/.test(line) && tableCells(line).every((cell) => /^:?-{3,}:?$/.test(cell))
}

// 单独成行的 ![说明](路径) 是一张图。只认站内绝对路径（/ 开头），外链不当图片用。
function imageSource(line: string) {
  const image = imagePattern.exec(line.trim())
  return image && /^\/(?!\/)/.test(image[2]) ? { alt: image[1], src: image[2] } : null
}

export function parseMarkdown(source: string): MarkdownBlock[] {
  const lines = source.replace(/\r\n?/g, '\n').split('\n')
  const blocks: MarkdownBlock[] = []
  let index = 0
  let headingIndex = 0

  while (index < lines.length) {
    const line = lines[index]
    if (!line.trim()) {
      index += 1
      continue
    }

    const fence = /^```/.exec(line)
    if (fence) {
      const content: string[] = []
      index += 1
      while (index < lines.length && !/^```/.test(lines[index])) {
        content.push(lines[index])
        index += 1
      }
      index += 1
      blocks.push({ type: 'code', text: content.join('\n') })
      continue
    }

    const heading = /^(#{1,4})\s+(.+)$/.exec(line)
    if (heading) {
      blocks.push({ type: 'heading', level: heading[1].length, text: heading[2], id: `section-${headingIndex++}` })
      index += 1
      continue
    }

    if (line.includes('|') && index + 1 < lines.length && isTableDivider(lines[index + 1])) {
      const headers = tableCells(line)
      const rows: string[][] = []
      index += 2
      while (index < lines.length && lines[index].includes('|') && lines[index].trim()) {
        rows.push(tableCells(lines[index]))
        index += 1
      }
      blocks.push({ type: 'table', headers, rows })
      continue
    }

    const image = imageSource(line)
    if (image) {
      blocks.push({ type: 'image', ...image })
      index += 1
      continue
    }

    if (/^\s*[-*]\s+/.test(line) || /^\s*\d+\.\s+/.test(line)) {
      const ordered = /^\s*\d+\.\s+/.test(line)
      const items: string[] = []
      const itemPattern = ordered ? /^\s*\d+\.\s+(.+)$/ : /^\s*[-*]\s+(.+)$/
      while (index < lines.length) {
        const item = itemPattern.exec(lines[index])
        if (!item) break
        items.push(item[1])
        index += 1
      }
      blocks.push({ type: 'list', ordered, items })
      continue
    }

    if (/^>\s?/.test(line)) {
      const content: string[] = []
      while (index < lines.length && /^>\s?/.test(lines[index])) {
        content.push(lines[index].replace(/^>\s?/, ''))
        index += 1
      }
      blocks.push({ type: 'quote', text: content.join(' ') })
      continue
    }

    const paragraph = [line.trim()]
    index += 1
    while (
      index < lines.length && lines[index].trim() &&
      !/^(#{1,4})\s+|^```|^>\s?|^\s*[-*]\s+|^\s*\d+\.\s+/.test(lines[index]) &&
      !imageSource(lines[index]) &&
      !(lines[index].includes('|') && index + 1 < lines.length && isTableDivider(lines[index + 1]))
    ) {
      paragraph.push(lines[index].trim())
      index += 1
    }
    blocks.push({ type: 'paragraph', text: paragraph.join(' ') })
  }

  return blocks
}

export function blockSearchText(block: MarkdownBlock) {
  if (block.type === 'list') return block.items.join(' ')
  if (block.type === 'table') return [...block.headers, ...block.rows.flat()].join(' ')
  if (block.type === 'image') return block.alt
  return block.text
}
