import { ref } from 'vue'

// Which view a new conversation is asked for with. The short one hides what the agent writes between
// its answers.
const place = 'reel.terminal.view'
const kept = (value: unknown) => value === 'short'

/** The choice of this browser. It is changed by setShort alone. */
export const short = ref(false)

export function setShort(to: boolean) {
    short.value = to
    try {
        localStorage.setItem(place, to ? 'short' : 'detailed')
    } catch { /* It holds until the page is closed. */ }
}

export function startView() {
    try {
        short.value = kept(localStorage.getItem(place))
    } catch { /* Nothing is kept: the detailed one. */ }
    // Another tab of the same Reel.
    window.addEventListener('storage', (event) => event.key === place && (short.value = kept(event.newValue)))
}
