<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useAction } from '../actions'
import type { Agreed, Discuss } from '../types'
import Icon from './Icon.vue'

/** What was agreed, for the person to change and confirm. Its parent keys it by the digest. */
const props = defineProps<{ address: string; draft: Agreed; discuss?: Discuss; stops: boolean; note: string }>()
const emit = defineEmits<{ again: [] }>()

// What the person changed outlasts a reload, and another conversation about the same text.
const key = 'reel.agreement.' + props.draft.digest
function kept() {
    try {
        return sessionStorage.getItem(key)
    } catch {
        return null
    }
}
function keep(text: string | null) {
    try {
        if (text === null || text === props.draft.text) sessionStorage.removeItem(key)
        else sessionStorage.setItem(key, text)
    } catch {
        // Without storage the text lasts as long as the page does.
    }
}
const text = ref(kept() ?? props.draft.text)
watch(text, keep, { flush: 'sync' })

// What the person ticked or unticked stands over what the text names, and is kept and cleared with the text.
const ticksKey = 'reel.takeback.' + props.draft.digest
function keptTicks(): Record<string, boolean> {
    try {
        return JSON.parse(sessionStorage.getItem(ticksKey) ?? '{}') ?? {}
    } catch {
        return {}
    }
}
const chosen = ref(keptTicks())
const accepted = computed(() => props.draft.accepted)
const ticked = (a: Agreed['accepted'][number]) => chosen.value[a.what] ?? a.named
function tick(what: string, on: boolean) {
    chosen.value = { ...chosen.value, [what]: on }
    try {
        sessionStorage.setItem(ticksKey, JSON.stringify(chosen.value))
    } catch {
        // Without storage the ticks last as long as the page does.
    }
}
function forget() {
    keep(null)
    try {
        sessionStorage.removeItem(ticksKey)
    } catch {
        // There was nothing to keep them in.
    }
}

const { busy, refusal, post } = useAction()
// The list goes only where one was shown: an empty one there says that nothing is taken back.
const takeBack = () => accepted.value.length > 0 && { take_back: accepted.value.filter(ticked).map((a) => a.what) }
const confirm = () => post(props.address + '/talk/confirm', { draft: props.draft.digest, text: text.value, ...takeBack() }, { onSuccess: forget })
const drop = () => post(props.address + '/talk/drop', { draft: props.draft.digest }, { onSuccess: forget })

const stage = computed(() => props.draft.stage)
const ask = computed(() => props.discuss?.ask ?? '')
const stopping = computed(() => props.discuss?.stops ?? props.stops)
const then = computed(() => props.discuss?.then ?? [])

const field = ref<HTMLTextAreaElement>()
onMounted(() => {
    // After a conversation the focus has nowhere to be; a field the person is in keeps it.
    if (document.activeElement === document.body) field.value?.focus()
})
</script>

<!-- The text is the agent's: it stands in a field, never as markup. -->
<template>
    <section class="dock agreement" aria-label="What you agreed">
        <p class="dock-kicker tone-wait"><Icon name="waiting" />What you agreed about {{ stage }}</p>
        <p class="c2">The agent wrote it. Change it as you like: the stage gets this text and nothing else of the conversation.</p>
        <textarea ref="field" v-model="text" class="field agreed" rows="6" maxlength="4000" :aria-label="'What you agreed about ' + stage" :disabled="busy" />
        <p v-if="ask" class="c2">It cannot be run again. {{ ask }}</p>
        <template v-else>
            <fieldset v-if="accepted.length" class="takes-back">
                <legend>You accepted these as proven. A ticked one is taken back, and {{ stage }} has to prove it again.</legend>
                <label v-for="a in accepted" :key="a.what">
                    <input type="checkbox" :checked="ticked(a)" :disabled="busy" @change="tick(a.what, ($event.target as HTMLInputElement).checked)" />
                    <span>Take back “{{ a.what }}”<span class="c3">{{ a.words }}</span></span>
                </label>
            </fieldset>
            <p v-if="stopping" class="c2">{{ stage }} is still working. It is stopped, and a new run of it goes on from the files as they are, with this text beside its inputs. The stopped one stays in the list.</p>
            <p v-else class="c2">A new run of {{ stage }} gets this text beside its inputs. The former one stays in the list.</p>
            <p v-if="then.length" class="c2">After it these run again: {{ then.join(', ') }}.</p>
        </template>
        <p v-if="note" class="c2" role="status">{{ note }}</p>
        <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
        <div class="actions stay">
            <button v-if="!ask" type="button" class="btn primary" :disabled="busy || !text.trim()" @click="confirm">{{ stopping ? 'Stop ' + stage + ' and run it again' : 'Run ' + stage + ' again' }}</button>
            <button type="button" class="btn" :disabled="busy" @click="emit('again')">Discuss further</button>
            <button type="button" class="btn" :disabled="busy" @click="drop">Drop it</button>
        </div>
    </section>
</template>
