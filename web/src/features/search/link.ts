import type { RoomKind } from '@/core/realtime'
import { isLink } from '@/core/realtime'

export function linkOf(input: string): string | null {
  const link = input.trim()
  return isLink(link) ? link : null
}

// 临时房间只允许点可识别为平台曲目的链接；普通网页链接仍只允许常驻房间。
export function pickableLink(input: string, kind: RoomKind | undefined): string | null {
  const link = linkOf(input)
  if (link === null || kind === undefined)
    return null
  return kind === 'persistent' || isBilibiliLink(link) || isSodaMusicLink(link) ? link : null
}

export function isSodaMusicLink(link: string): boolean {
  const url = new URL(link)
  const host = url.hostname.toLowerCase()
  const trackId = url.searchParams.get('track_id')
  const canonical = host === 'music.douyin.com' && url.pathname === '/qishui/share/track'
    && trackId !== null && /^\d+$/.test(trackId)
  const short = host === 'qishui.douyin.com' && /^\/s\/[A-Za-z0-9_-]+\/?$/.test(url.pathname)
  return canonical || short
}

export function isBilibiliLink(link: string): boolean {
  const host = new URL(link).hostname
  return host === 'b23.tv' || host === 'bilibili.com' || host.endsWith('.bilibili.com')
}
