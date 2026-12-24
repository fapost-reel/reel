// A reading of an issue: it takes minutes and spends tokens, so one at a time, and it ends when its
// request goes.
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { tell } from './actions'

export function useReading() {
    /** What is shown of the reading that goes, "" when none does. */
    const reading = ref('')
    const failed = ref('')
    // The daemon ends the reading when the request goes. A browser may keep a page it left, with its
    // requests, for the way back, so leaving ends it too.
    let asking: AbortController | undefined
    const stop = () => asking?.abort()
    onMounted(() => window.addEventListener('pagehide', stop))
    onBeforeUnmount(() => {
        window.removeEventListener('pagehide', stop)
        stop()
    })

    /** Nothing comes back when a reading goes already, was stopped or failed. */
    async function read<T>(shown: string, path: string, body?: Record<string, unknown>): Promise<T | undefined> {
        if (reading.value) return
        reading.value = shown
        failed.value = ''
        const { signal } = (asking = new AbortController())
        try {
            const answer = await tell<T>(path, signal, body)
            return signal.aborted ? undefined : answer
        } catch (error) {
            if (signal.aborted) return
            failed.value = error instanceof TypeError
                ? 'Reel does not answer. Check that it runs, then read the issue again.'
                : 'The issue could not be asked for. Reload the page, then try again.'
        } finally {
            reading.value = ''
        }
    }

    return { reading, failed, read, stop }
}
