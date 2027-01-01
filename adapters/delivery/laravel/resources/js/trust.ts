import { computed, inject, provide, type ComputedRef, type InjectionKey } from 'vue'
import type { Trust } from './types'

/** What a project or folder without a yes is called. */
export const trustState = (trust: Trust) => (trust === 'no' ? 'Not trusted' : 'Waits for your answer')

/** The id of the words that say why nothing starts, for the buttons that point to them. */
export const trustBar = 'trust-bar'

const key: InjectionKey<ComputedRef<string>> = Symbol('untrusted')

/** Why nothing starts in the project, "" with a yes. A page that says nothing of trust starts as before. */
export const whyUntrusted = (trust: Trust | undefined) =>
    trust === undefined || trust === 'yes' ? '' : trustState(trust) + ': nothing starts in this project before your yes.'

export function provideTrust(trust: () => Trust | undefined) {
    provide(key, computed(() => whyUntrusted(trust())))
}

export const useUntrusted = () => inject(key, computed(() => ''))
