import type { IconName } from './components/Icon.vue'

/** A row of a Dropdown. The note stands under the name, the title is only searched and shown on hover. */
export interface Choice<T extends string = string> { value: T; name: string; note?: string; title?: string; icon?: IconName }

/** The rows of a list of names by value. */
export const choicesOf = <T extends string>(names: Record<T, string>): Choice<T>[] =>
    (Object.entries(names) as [T, string][]).map(([value, name]) => ({ value, name }))
