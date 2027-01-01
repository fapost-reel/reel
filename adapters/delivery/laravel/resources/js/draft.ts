// A task not yet created. The page keeps it itself, as it does the marks on knowledge: it reloads by
// itself when Reel restarts, and a long text would be lost.
import { reactive, watch } from 'vue'

/** How much of the route a task takes; "" is the person's own setting. */
export const depths = [
    { value: '', name: 'My setting' },
    { value: 'full', name: 'Full' },
    { value: 'lean', name: 'Lean' },
    { value: 'hotfix', name: 'Hotfix' },
]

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
    depth: string
    priority: number
    /** Names what was kept of the issue that filled the form; "" when none did. */
    card: string
    /** Names the conversation had about it, "" for none; the created task takes over what was said. */
    talk: string
}

export const emptyDraft = (): Draft => ({ title: '', id: '', goal: '', depth: '', priority: 4, card: '', talk: '' })

/** What was kept, as far as it can be read; anything else is as in an empty draft. */
function read(key: string): Draft {
    const draft = emptyDraft()
    try {
        const kept = JSON.parse(sessionStorage.getItem(key) ?? '{}') as Record<string, unknown>
        for (const name of ['title', 'id', 'goal', 'card', 'talk'] as const) {
            const value = kept[name]
            if (typeof value === 'string') draft[name] = value
        }
        const { criteria, priority } = kept
        // A draft of the form that asked for criteria: what was typed there goes on in the goal.
        const typed = (Array.isArray(criteria) ? criteria : []).filter((c): c is string => typeof c === 'string' && !!c.trim())
        if (typed.length) draft.goal = [draft.goal.trimEnd(), 'Acceptance criteria:\n' + typed.map((c) => '- ' + c.trim()).join('\n')].filter(Boolean).join('\n\n')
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

/** of, when given, names what the task being filed mends, a red check or a defect: that form is kept apart from the person's own. */
export function useDraft(project: string, of = '') {
    const own = 'reel.new-task.' + project
    let key = own + of
    const draft = reactive(read(key))
    // At once, not on the next tick: the page may be gone or reloaded before it.
    // A form the person emptied is another task's: what was said about this one does not go with it.
    watch(
        () => !draft.title && !draft.id && !draft.goal,
        (empty) => empty && (draft.talk = ''),
        { flush: 'sync' },
    )
    watch(draft, () => {
        // An emptied form is another task's: what was read for this one does not go with it.
        if (!draft.title && !draft.id && !draft.goal) draft.card = ''
        keep(key, draft)
    }, { deep: true, flush: 'sync' })

    // Also after the page has gone, when nothing watches: a created task takes the page elsewhere.
    function clear() {
        Object.assign(draft, emptyDraft())
        keep(key, draft)
        // The task the form was kept apart for is made: what is typed into it from now on is the person's own.
        if (key === own) return
        key = own
        Object.assign(draft, read(key))
    }

    return { draft, clear }
}
