// What a person typed and did not send yet. A page that loads itself anew would lose it, so it waits.
import { ref } from 'vue'

type Field = HTMLInputElement | HTMLTextAreaElement

const fields = new Set<Field>()
const holds = (target: EventTarget | null): target is Field =>
    target instanceof HTMLTextAreaElement || (target instanceof HTMLInputElement && !['checkbox', 'radio', 'button', 'submit', 'range'].includes(target.type))

document.addEventListener('input', (event) => holds(event.target) && fields.add(event.target), true)

/** Whether a field on the page still holds what the person typed there. */
export function typed(): boolean {
    for (const field of fields) if (!field.isConnected || !field.value) fields.delete(field)
    return fields.size > 0
}

/** Another build of Reel runs, and the page waits with loading itself anew. */
export const newer = ref(false)

/** Loads the page anew, unless that would lose what the person typed: then whoever asked asks again. */
export function loadAnew() {
    newer.value = typed()
    if (!newer.value) location.reload()
}
