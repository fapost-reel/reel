// What a person does from a page: one request at a time, and what came of a refused one.
import { router } from '@inertiajs/vue3'
import { ref } from 'vue'

export interface Options {
    onError?: (errors: Record<string, string>) => void
    onSuccess?: () => void
    /** The request is over, however it ended. */
    onFinish?: () => void
    /** What to say when only fields were refused, on a page that marks them. */
    fields?: string
}

export function useAction() {
    const busy = ref(false)
    // Kept here: the next live refresh brings the page's errors anew, without this one.
    const refusal = ref('')

    function post(path: string, data: Record<string, unknown> = {}, options: Options = {}) {
        if (busy.value) return
        busy.value = true
        refusal.value = ''
        router.post(path, data as never, {
            preserveScroll: true,
            preserveState: true,
            onError: (errors) => {
                refusal.value = errors.saved ?? errors.action ?? errors.start ?? errors.path ?? options.fields ?? 'Nothing was done.'
                options.onError?.(errors)
            },
            onSuccess: () => options.onSuccess?.(),
            onHttpException: () => {
                refusal.value = 'The request failed; nothing is known to have changed. Reload the page.'
                return false
            },
            onNetworkError: () => {
                refusal.value = 'Reel does not answer; nothing is known to have changed.'
                return false
            },
            onFinish: () => {
                busy.value = false
                options.onFinish?.()
            },
        })
    }

    return { busy, refusal, post }
}

/** Asks the daemon for a list; the error says why there is none. */
export async function ask<T>(path: string): Promise<T> {
    const answer = await fetch(path, { credentials: 'same-origin', cache: 'no-store', headers: { Accept: 'application/json' } })
    if (!answer.ok) throw new Error('Reel answered ' + answer.status + '.')
    return (await answer.json()) as T
}

/**
 * Asks the daemon to do something and answer in JSON, outside Inertia: the answer may be minutes
 * away, and a visit would hold the page's refreshes until then.
 */
export async function tell<T>(path: string, signal: AbortSignal, body?: Record<string, unknown>): Promise<T> {
    const token = document.querySelector<HTMLMetaElement>('meta[name="csrf-token"]')?.content ?? ''
    const answer = await fetch(path, {
        method: 'POST', credentials: 'same-origin', cache: 'no-store', signal,
        headers: { Accept: 'application/json', 'X-CSRF-TOKEN': token, ...(body && { 'Content-Type': 'application/json' }) },
        body: body && JSON.stringify(body),
    })
    if (!answer.ok) throw new Error('Reel answered ' + answer.status + '.')
    return (await answer.json()) as T
}
