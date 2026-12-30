// Brand logo: shows the custom uploaded logo + panel name when configured,
// otherwise the bundled wordmark. The default mark is a bundled SVG
// import (Vite emits it under /assets/ with a relative URL, so it resolves under
// the per-install secret panel path — an absolute "/favicon.svg" would not).
import { useEffect, useState } from 'react'
import logoUrl from './assets/logo.svg'
import i18n from './i18n'
import { useBrand } from './brand'

export function BrandLogo({ size = 30 }: { size?: number }) {
  const brand = useBrand()
  const isDefault = brand.panel_name === brand.default_name && !brand.has_custom_logo
  const imgSize = `${(size + 6) / 16}rem`
  const src = brand.has_custom_logo ? brand.logoURL : logoUrl

  // min-w-0 + truncate: in a cramped flex row (the desktop header) the wordmark must
  // give way by ellipsing, not by overflowing its box — an overflowing wordmark used
  // to render underneath the version badge sitting next to it. The mark itself never
  // shrinks, so it can't be squashed out of proportion.
  return (
    <span className="inline-flex min-w-0 items-center gap-2.5">
      <img
        src={src}
        className="shrink-0"
        style={{ width: imgSize, height: imgSize, objectFit: 'contain' }}
        alt=""
      />
      <span
        className="min-w-0 truncate font-extrabold leading-none tracking-tight text-accent"
        style={{ fontSize: `${(size * 0.72) / 16}rem` }}
      >
        {isDefault ? i18n.t('brand.defaultName') : brand.panel_name}
      </span>
    </span>
  )
}

const isNewYear = (d = new Date()) =>
  (d.getMonth() === 11 && d.getDate() === 31) || (d.getMonth() === 0 && d.getDate() === 1)

// NewYearTree stands after the panel's name on 31 December and 1 January, by the
// viewer's own clock. Looked at every minute: the console is left open for days.
export function NewYearTree() {
  const [show, setShow] = useState(isNewYear)
  useEffect(() => {
    const id = setInterval(() => setShow(isNewYear()), 60_000)
    return () => clearInterval(id)
  }, [])
  if (!show) return null
  return (
    <svg data-rp-ui="new-year" viewBox="0 0 24 24" className="size-4.5 shrink-0" aria-hidden="true">
      <path d="M10.5 19h3v3.5h-3z" fill="#8a5a33" />
      <path d="M12 3 7 9.5h2.5L5.5 14H8l-4.5 5.5h17L16 14h2.5l-4-4.5H17z" fill="#1f9d55" />
      <path d="m12 .8.9 1.7 1.9.3-1.4 1.3.3 1.9-1.7-.9-1.7.9.3-1.9-1.4-1.3 1.9-.3z" fill="#f5b301" />
      <circle cx="10.5" cy="11.5" r="1" fill="#f04438" />
      <circle cx="14" cy="14.5" r="1" fill="#f5b301" />
      <circle cx="9" cy="16.8" r="1" fill="#53b1fd" />
      <circle cx="15.5" cy="17.5" r="1" fill="#f04438" />
    </svg>
  )
}
