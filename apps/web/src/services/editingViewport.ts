const viewport = window.visualViewport
const mobile = window.matchMedia('(width < 1024px)')
const root = document.documentElement
let frame = 0

function update() {
  cancelAnimationFrame(frame)
  frame = requestAnimationFrame(() => {
    const field = document.activeElement
    const editing = field instanceof HTMLElement && field.matches(
      'textarea, select, input:not([type=checkbox],[type=radio],[type=file],[type=button],[type=submit]), [contenteditable=true]',
    )

    if (!viewport || !mobile.matches || !editing || viewport.scale !== 1) {
      root.style.removeProperty('--editing-height')
      root.style.removeProperty('--editing-top')
      return
    }

    root.style.setProperty('--editing-height', `${viewport.height}px`)
    root.style.setProperty('--editing-top', `${viewport.offsetTop}px`)
    const bounds = field.getBoundingClientRect()
    if (bounds.bottom > viewport.offsetTop + viewport.height - 12 || bounds.top < viewport.offsetTop + 12) {
      field.scrollIntoView({ block: 'center', inline: 'nearest' })
    }
  })
}

export function installEditingViewport() {
  viewport?.addEventListener('resize', update)
  viewport?.addEventListener('scroll', update)
  document.addEventListener('focusin', update)
  document.addEventListener('focusout', update)
  mobile.addEventListener('change', update)
}
