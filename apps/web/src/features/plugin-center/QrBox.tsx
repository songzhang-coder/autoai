import { useEffect, useState } from 'react'
import QRCode from 'qrcode'

/** 把一段文本画成二维码图；空内容时占位，避免整块扫码区消失。 */
export function QrBox({ text }: { text: string }) {
  const [src, setSrc] = useState('')

  useEffect(() => {
    if (!text) {
      setSrc('')
      return
    }
    let live = true
    void QRCode.toDataURL(text, { width: 220, margin: 2, errorCorrectionLevel: 'L' }).then((url) => {
      if (live) setSrc(url)
    })
    return () => {
      live = false
    }
  }, [text])

  if (!text.trim()) {
    return <p className="pc-setting-hint">二维码加载中，或点上方「刷新二维码」</p>
  }
  if (!src) return <p className="pc-setting-hint">正在生成二维码…</p>
  return <img className="pc-qr" src={src} width={220} height={220} alt="二维码" />
}
