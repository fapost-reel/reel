import { computed, inject, provide, type ComputedRef, type InjectionKey } from 'vue'
import { words } from './format'
import type { Forge } from './types'

// The words of a project's forge. Only this file knows them.

/** A server that names no forge at all, such as a demo's. */
const github: Forge = { service: 'GitHub', request: 'pull request', tool: 'gh' }

const first = (text: string) => text.charAt(0).toUpperCase() + text.slice(1)

export function forgeWords(forge: Forge = github) {
    const { service, request } = forge
    return {
        service,
        request,
        // For the start of a sentence or a label.
        Service: first(service),
        Request: first(request),
        tool: forge.tool || github.tool,
        // What stands before a request's number.
        sigil: request === github.request ? '#' : '!',
        /** A kind of artifact, or a list of them, as a person reads it. */
        kind: (value: string) => words(value).replaceAll(github.request, request),
    }
}

export type ForgeWords = ReturnType<typeof forgeWords>

export const forgeKey: InjectionKey<ComputedRef<ForgeWords>> = Symbol('forge')

/** For the layout of a project's page: its words go to everything below it. A page stands above and makes its own. */
export const provideForge = (forge: () => Forge | undefined) => provide(forgeKey, computed(() => forgeWords(forge())))

export const useForge = () => inject(forgeKey, () => computed(() => forgeWords()), true)
