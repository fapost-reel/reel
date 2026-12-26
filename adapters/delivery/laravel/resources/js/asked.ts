/** What a stage asked and what it was answered, read out of the files the two are kept in. */

export interface AskedQuestion { id: string; text: string; options: string[]; recommended: string; reason: string }
export interface GivenAnswer { id: string; choice: string; reason: string }

const text = (value: unknown) => (typeof value === 'string' ? value : '')
const isRecord = (value: unknown): value is Record<string, unknown> => typeof value === 'object' && value !== null

/** The list a file holds under a name; null for a file of another form, which is then shown as it is. */
function listOf(content: string, name: string): Record<string, unknown>[] | null {
    try {
        const file: unknown = JSON.parse(content)
        const list = isRecord(file) ? file[name] : null
        return Array.isArray(list) && list.length && list.every(isRecord) ? list : null
    } catch {
        return null
    }
}

export function questionsIn(content: string): AskedQuestion[] | null {
    const list = listOf(content, 'questions')
    if (!list?.every((q) => text(q.text) && Array.isArray(q.options))) return null
    return list.map((q) => ({ id: text(q.id), text: text(q.text), options: (q.options as unknown[]).map(text), recommended: text(q.recommended), reason: text(q.reason) }))
}

export function answersIn(content: string): GivenAnswer[] | null {
    const list = listOf(content, 'answers')
    if (!list?.every((a) => text(a.id) && text(a.choice))) return null
    return list.map((a) => ({ id: text(a.id), choice: text(a.choice), reason: text(a.reason) }))
}
