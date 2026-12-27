import { ref, watch } from 'vue'

/** A yes or no the browser remembers under a name, first as given. One that keeps nothing starts anew each time. */
export function remember(name: string, first = false) {
    const on = ref(first)
    try {
        on.value = (localStorage.getItem(name) ?? (first ? 'yes' : 'no')) === 'yes'
    } catch { /* Nothing is kept. */ }
    watch(on, (now) => {
        try {
            localStorage.setItem(name, now ? 'yes' : 'no')
        } catch { /* Nothing is kept. */ }
    })
    return on
}
