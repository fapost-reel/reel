// A task not yet created. It is the one thing a page keeps itself: the page reloads by itself when
// Reel restarts, and a long text would be lost.
import { reactive, watch } from 'vue'

export const classes = ['T0', 'T1', 'T2', 'T3', 'T4']

/** How much of the route a task takes; "" is the person's own setting. */
export const depths = [
    { value: '', name: 'My setting' },
    { value: 'full', name: 'Full' },
    { value: 'lean', name: 'Lean' },
    { value: 'hotfix', name: 'Hotfix' },
]

/** Why a hotfix of the class cannot be, or "". */
export const hotfixRefused = (draft: { class: string; depth: string }) =>
    draft.depth === 'hotfix' && (draft.class === 'T3' || draft.class === 'T4')
        ? 'The hotfix route stops at T2. Choose another route, or a class from T0 to T2.'
        : ''

/** Jig's scale of priorities: the number is the place in the list. */
export const priorities = [
    'broken or dangerous',
    'a bug a user meets',
    'stops a user doing their work',
    'friction',
    'an improvement or a new capability',
    'some day',
]

export interface Draft {
    title: string
    /** As the person wrote it; "" while it follows the title. */
    id: string
    goal: string
    criteria: string[]
    class: string
    depth: string
    priority: number
}

export const emptyDraft = (): Draft => ({ title: '', id: '', goal: '', criteria: [''], class: 'T1', depth: '', priority: 4 })

/** What was kept, as far as it can be read; anything else is as in an empty draft. */
function read(key: string): Draft {
    const draft = emptyDraft()
    try {
        const kept = JSON.parse(sessionStorage.getItem(key) ?? '{}') as Record<string, unknown>
        for (const name of ['title', 'id', 'goal'] as const) {
            const value = kept[name]
            if (typeof value === 'string') draft[name] = value
        }
        const { criteria, priority } = kept
        if (Array.isArray(criteria) && criteria.length && criteria.every((c) => typeof c === 'string')) draft.criteria = criteria
        if (classes.includes(kept.class as string)) draft.class = kept.class as string
        if (depths.some((d) => d.value === kept.depth)) draft.depth = kept.depth as string
        if (typeof priority === 'number' && priority in priorities) draft.priority = priority
    } catch {
        // No storage, or something else under this name: the form starts empty.
    }
    return draft
}

function keep(key: string, draft: Draft) {
    try {
        if (JSON.stringify(draft) === JSON.stringify(emptyDraft())) sessionStorage.removeItem(key)
        else sessionStorage.setItem(key, JSON.stringify(draft))
    } catch {
        // Without storage the draft lasts as long as the page does.
    }
}

export function useDraft(project: string) {
    const key = 'reel.new-task.' + project
    const draft = reactive(read(key))
    // At once, not on the next tick: the page may be gone or reloaded before it.
    watch(draft, () => keep(key, draft), { deep: true, flush: 'sync' })

    // Also after the page has gone, when nothing watches: a created task takes the page elsewhere.
    function clear() {
        Object.assign(draft, emptyDraft())
        keep(key, draft)
    }

    return { draft, clear }
}
