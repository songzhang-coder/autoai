import { marked } from 'marked'
import {
  escapeHtml,
  linkifyFileRefsInHtml,
  type KnownPathIndex,
} from '../chatFileLink'
import { linkifyUrlsInHtml } from '../chatUrlLink'

/** 将命令参数中的 URL 渲染成链接，其余参数保持纯文本。 */
function renderCommandArgsHtml(text: string): string {
  const urlRe = /(https?:\/\/[^\s<>"']+)/g
  let html = ''
  let last = 0
  let match: RegExpExecArray | null
  while ((match = urlRe.exec(text))) {
    if (match.index > last) {
      html += escapeHtml(text.slice(last, match.index))
    }
    const url = match[1]
    html +=
      '<a class="chat-url-link chat-command-arg-link" href="' +
      escapeHtml(url) +
      '">' +
      escapeHtml(url) +
      '</a>'
    last = match.index + url.length
  }
  if (last < text.length) {
    html += escapeHtml(text.slice(last))
  }
  return html
}

type PendingCommand = {
  commandMessage: string
  commandName: string
  commandArgs: string
}

/**
 * 会话结构化卡片（斜杠命令 / 技能加载共用同一 DOM 与样式）。
 * icon 为 codicon 名（不含前缀）；argsHtml 已转义/链化。
 */
function renderHostCardHtml(opts: {
  icon: string
  name: string
  argsHtml?: string
  extraClass?: string
}): string {
  let html =
    '<div class="chat-command-card' +
    (opts.extraClass ? ' ' + opts.extraClass : '') +
    '">'
  html += '<div class="chat-command-card-header">'
  html +=
    '<span class="codicon codicon-' +
    escapeHtml(opts.icon) +
    ' chat-command-card-icon" aria-hidden="true"></span>'
  html +=
    '<span class="chat-command-card-name">' +
    escapeHtml(opts.name.trim()) +
    '</span>'
  html += '</div>'
  if (opts.argsHtml?.trim()) {
    html +=
      '<div class="chat-command-card-args">' + opts.argsHtml.trim() + '</div>'
  }
  html += '</div>'
  return html
}

function renderSkillCardHtml(name: string): string {
  const label = name.trim() || 'skill'
  return renderHostCardHtml({
    icon: 'book',
    name: '已加载技能 ' + label,
    extraClass: 'chat-skill-card',
  })
}

/** 从技能加载正文或路径末段取技能名。 */
function skillNameFromLoadBody(body: string): string {
  const fm = body.match(/^---\r?\n([\s\S]*?)\r?\n---/m)
  if (fm) {
    const nameLine = fm[1].match(/^name:\s*(.+)$/m)
    if (nameLine) {
      const name = nameLine[1].trim()
      if (name) return name
    }
  }
  const dir = body.match(/^Base directory for this skill:\s*(.+)$/m)
  if (dir) {
    const parts = dir[1]
      .trim()
      .replace(/\\/g, '/')
      .split('/')
      .filter(Boolean)
    if (parts.length) return parts[parts.length - 1]
  }
  const heading = body.match(/^#\s*skill\s+(\S+)/im)
  if (heading) return heading[1].trim()
  return 'skill'
}

/**
 * 历史会话里完整技能正文、或新的 <skill-loaded> 短标签 → 简短「已加载技能」卡片。
 */
function renderSkillLoadMarkup(text: string): string | null {
  const trimmed = text.trim()
  if (!trimmed) return null

  if (trimmed.includes('<skill-loaded>')) {
    const names: string[] = []
    const re = /<skill-loaded>([\s\S]*?)<\/skill-loaded>/g
    let match: RegExpExecArray | null
    while ((match = re.exec(trimmed))) {
      const name = match[1].trim()
      if (name) names.push(name)
    }
    if (!names.length) return null
    return names.map(renderSkillCardHtml).join('')
  }

  if (
    trimmed.startsWith('Base directory for this skill:') ||
    trimmed.startsWith('Restored invoked skills after compact:')
  ) {
    const chunks = trimmed
      .split(/(?=^Base directory for this skill:)/m)
      .map((part) => part.trim())
      .filter(
        (part) =>
          part.startsWith('Base directory for this skill:') ||
          /^#\s*skill\s+/im.test(part),
      )
    const names = (
      chunks.length
        ? chunks
        : [trimmed]
    ).map(skillNameFromLoadBody)
    const unique = [...new Set(names.filter(Boolean))]
    if (!unique.length) return null
    return unique.map(renderSkillCardHtml).join('')
  }

  return null
}

/**
 * 将斜杠命令 XML 聚合为命令卡片。
 * command-message/name/args 属于同一次调用，遇到输出块或普通文本时结束当前卡片。
 */
function renderSlashCommandMarkup(text: string): string | null {
  if (
    !text.includes('<command-message>') &&
    !text.includes('<command-name>') &&
    !text.includes('<command-args>') &&
    !text.includes('<local-command-stdout>') &&
    !text.includes('<local-command-stderr>')
  ) {
    return null
  }

  const tagRe =
    /<(command-message|command-name|command-args|skill-format|local-command-stdout|local-command-stderr)>([\s\S]*?)<\/\1>/g
  let html = ''
  let last = 0
  let match: RegExpExecArray | null
  let pendingCommand: PendingCommand | null = null

  const flushCommandCard = () => {
    if (!pendingCommand) return
    const command = pendingCommand
    const label =
      command.commandName ||
      (command.commandMessage
        ? '/' + command.commandMessage.replace(/^\/+/, '')
        : '')
    html += renderHostCardHtml({
      icon: 'terminal',
      name: label,
      argsHtml: command.commandArgs.trim()
        ? renderCommandArgsHtml(command.commandArgs.trim())
        : undefined,
    })
    pendingCommand = null
  }

  while ((match = tagRe.exec(text))) {
    if (match.index > last) {
      const rest = text.slice(last, match.index).trim()
      if (rest) {
        flushCommandCard()
        html +=
          '<span class="chat-slash-xml-rest">' + escapeHtml(rest) + '</span>'
      }
    }
    const tag = match[1]
    const inner = match[2].replace(/^\n+|\n+$/g, '')
    if (
      tag === 'command-message' ||
      tag === 'command-name' ||
      tag === 'command-args' ||
      tag === 'skill-format'
    ) {
      pendingCommand ??= {
        commandMessage: '',
        commandName: '',
        commandArgs: '',
      }
      if (tag === 'command-message') {
        pendingCommand.commandMessage = inner.trim()
      } else if (tag === 'command-name') {
        pendingCommand.commandName = inner.trim()
      } else if (tag === 'command-args') {
        pendingCommand.commandArgs = inner.trim()
      }
    } else {
      flushCommandCard()
      const className =
        tag === 'local-command-stdout'
          ? 'chat-local-command-stdout'
          : 'chat-local-command-stderr'
      html += '<pre class="' + className + '">' + escapeHtml(inner) + '</pre>'
    }
    last = match.index + match[0].length
  }

  flushCommandCard()
  if (last < text.length) {
    const tail = text.slice(last).trim()
    if (tail) {
      html +=
        '<span class="chat-slash-xml-rest">' + escapeHtml(tail) + '</span>'
    }
  }
  return html || null
}

/** 按聊天展示规则把 Markdown 文本转换为 HTML。 */
export function renderTranscriptMarkdown(
  text: string,
  knownPaths?: KnownPathIndex,
): string {
  if (!text) return ''
  const html = marked.parse(text, {
    async: false,
    breaks: true,
    gfm: true,
  }) as string
  return linkifyUrlsInHtml(linkifyFileRefsInHtml(html, knownPaths))
}

/** 识别需要特殊展示的用户消息并生成对应 HTML。 */
export function renderTranscriptMessageMarkup(text: string): string {
  if (!text) return ''
  return renderSlashCommandMarkup(text) || renderSkillLoadMarkup(text) || ''
}
