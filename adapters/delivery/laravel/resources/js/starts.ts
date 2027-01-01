// What holds the start by hand of a task, asked of Reel before anybody presses. A press asks anew, so
// nothing here keeps a button from being pressed, and with no answer nothing is said.
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from 'vue'
import { ask } from './actions'
import type { RunEntry } from './types'

export interface Held {
    why: string
    /** The run that holds it, "" for none. */
    run: string
}

/** The window's focus asks git and the forge again no sooner than this. */
const freshFor = 30_000

const over = ['completed', 'failed', 'cancelled', 'superseded']

export function useHeldStarts(project: () => string, tasks: () => string[], runs: () => RunEntry[]) {
    /** The held tasks alone, by their ids. */
    const held = shallowRef<Record<string, Held>>({})
    /** The tasks the last answer was of, "" while there is none. */
    const answeredFor = ref('')
    // Strings: a live refresh brings the same lists anew, and that is no reason to ask.
    // The ids are sorted: a task moved in the queue is the same question.
    const of = computed(() => project() + ' ' + [...tasks()].sort().join(' '))
    const unfinished = computed(() => runs().filter((r) => !over.includes(r.status)).map((r) => r.id).join(' '))
    const asking = ref(false)
    let asked = 0
    let askedAt = 0

    async function again() {
        const mine = ++asked
        const question = of.value
        const ids = tasks()
        if (!ids.length) return forget()
        askedAt = Date.now()
        asking.value = true
        try {
            const got = await ask<{ tasks: (Held & { task: string })[] }>('/projects/' + project() + '/starts?' + new URLSearchParams(ids.map((id) => ['task', id])))
            if (mine !== asked) return
            held.value = Object.fromEntries(got.tasks.filter((t) => t.why).map((t) => [t.task, { why: t.why, run: t.run }]))
            answeredFor.value = question
        } catch {
            if (mine === asked) forget()
        } finally {
            if (mine === asked) asking.value = false
        }
    }
    function forget() {
        asking.value = false
        held.value = {}
        answeredFor.value = ''
    }

    watch(project, forget)
    watch([of, unfinished], () => void again(), { immediate: true })
    const focused = () => {
        if (Date.now() - askedAt >= freshFor) void again()
    }
    onMounted(() => window.addEventListener('focus', focused))
    onBeforeUnmount(() => window.removeEventListener('focus', focused))

    return { held, asking, answered: computed(() => answeredFor.value === of.value), again }
}
