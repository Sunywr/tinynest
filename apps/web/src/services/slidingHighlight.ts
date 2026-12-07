import type { ObjectDirective } from 'vue'

const dispose = new WeakMap<HTMLElement, () => void>()

export const slidingHighlight: ObjectDirective<HTMLElement, string> = {
  mounted(group, { value: selector }) {
    const indicator = document.createElement('span')
    indicator.className = 'sliding-highlight'
    indicator.setAttribute('aria-hidden', 'true')
    group.prepend(indicator)
    let hovered: HTMLElement | undefined
    let frame = 0

    function render() {
      const selected = group.querySelector<HTMLElement>(`${selector}.active`)
      const target = hovered?.isConnected && !hovered.matches(':disabled') ? hovered : selected
      if (!target) {
        indicator.style.opacity = '0'
        return
      }
      indicator.style.width = `${target.offsetWidth}px`
      indicator.style.height = `${target.offsetHeight}px`
      indicator.style.transform = `translate(${target.offsetLeft}px, ${target.offsetTop}px)`
      indicator.style.opacity = '1'
    }

    function schedule() {
      cancelAnimationFrame(frame)
      frame = requestAnimationFrame(render)
    }

    function pointerOver(event: PointerEvent) {
      if (event.pointerType === 'touch') return
      const target = (event.target as Element).closest<HTMLElement>(selector)
      hovered = target?.parentElement === group ? target : undefined
      schedule()
    }

    function reset() {
      hovered = undefined
      schedule()
    }

    const resize = new ResizeObserver(schedule)
    function observeItems() {
      resize.disconnect()
      resize.observe(group)
      group.querySelectorAll(selector).forEach(item => resize.observe(item))
      schedule()
    }

    const mutations = new MutationObserver(observeItems)
    mutations.observe(group, { subtree: true, childList: true, attributes: true, attributeFilter: ['class', 'disabled'] })
    group.addEventListener('pointerover', pointerOver)
    group.addEventListener('pointerleave', reset)
    group.addEventListener('pointercancel', reset)
    group.classList.add('has-sliding-highlight')
    observeItems()
    render()

    dispose.set(group, () => {
      resize.disconnect()
      mutations.disconnect()
      cancelAnimationFrame(frame)
      group.removeEventListener('pointerover', pointerOver)
      group.removeEventListener('pointerleave', reset)
      group.removeEventListener('pointercancel', reset)
      indicator.remove()
    })
  },
  beforeUnmount(group) {
    dispose.get(group)?.()
  },
}
