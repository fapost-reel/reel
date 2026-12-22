import { onBeforeUnmount, onMounted, ref, watch, type Ref } from 'vue'

/**
 * The server's time as it passes: from the time of the last answer, by the browser's steady
 * clock, not by its date. It stands while the page is not going, so that nothing grows on a page
 * that no longer hears. A person who asked for less movement gets it only with new answers.
 */
export function useClock(serverNow: () => string, going: () => boolean): Ref<number> {
    let at = Date.parse(serverNow())
    let since = performance.now()
    const now = ref(at)
    watch(serverNow, (next) => {
        at = Date.parse(next)
        since = performance.now()
        now.value = at
    })
    let tick: ReturnType<typeof setInterval> | undefined
    onMounted(() => {
        if (window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) return
        tick = setInterval(() => {
            if (going()) now.value = at + performance.now() - since
        }, 1000)
    })
    onBeforeUnmount(() => clearInterval(tick))
    return now
}
