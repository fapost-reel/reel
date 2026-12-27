<script setup lang="ts">
import type { Span } from '../prose'

/** One line of a document: words, code and what leads somewhere. */
defineProps<{ spans: Span[]; leads: (to: string) => (() => void) | string | undefined }>()
const web = (to: (() => void) | string | undefined) => (typeof to === 'string' ? to : undefined)
const act = (to: (() => void) | string | undefined) => typeof to === 'function' && to()
</script>

<template>
    <template v-for="(s, i) in spans" :key="i">
        <template v-if="s.kind === 'text'">{{ s.text }}</template>
        <code v-else-if="s.kind === 'code'">{{ s.text }}</code>
        <strong v-else-if="s.kind === 'strong'">{{ s.text }}</strong>
        <em v-else-if="s.kind === 'em'">{{ s.text }}</em>
        <template v-else-if="s.kind === 'link'">
            <a v-if="web(leads(s.to))" :href="web(leads(s.to))" target="_blank" rel="noreferrer">{{ s.text }}</a>
            <button v-else-if="leads(s.to)" type="button" class="prose-link" @click="act(leads(s.to))">{{ s.text }}</button>
            <span v-else :title="s.to">{{ s.text }}</span>
        </template>
    </template>
</template>
