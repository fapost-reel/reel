<script setup lang="ts">
/** A provider and one of its models, as two lists; the last row of the models takes a name that is typed. */
import { computed, ref, watch } from 'vue'
import type { FlowExecutor, FlowProps } from '../flow'
import Dropdown from './Dropdown.vue'

const props = defineProps<{ providers: FlowProps['providers']; current: FlowExecutor | null; running?: FlowExecutor; id: string; placeholder?: string; disabled?: boolean }>()
const emit = defineEmits<{ choose: [executor: FlowExecutor] }>()

const OTHER = 'Other model…'
const key = (runtime: string, provider: string) => runtime + '/' + provider
const held = computed(() => (props.current ? key(props.current.runtime, props.current.provider) : ''))

const picked = ref('')
const model = ref('')
const typed = ref('')
const typing = ref(false)

// With no choice of its own the lists still start at what the stage runs on.
const starts = computed(() => (props.running ? key(props.running.runtime, props.running.provider) : ''))
const provider = computed(() => props.providers.find((p) => key(p.runtime, p.provider) === (picked.value || starts.value)) ?? props.providers[0])
/** The name the current executor has among the chosen provider's, "" where it is another's. */
const named = () => (props.current && held.value === key(provider.value?.runtime ?? '', provider.value?.provider ?? '') ? props.current.model : '')
function back() {
    typing.value = false
    typed.value = ''
    picked.value = held.value || picked.value
    model.value = named()
}
watch(() => [held.value, props.current?.model], back, { immediate: true })
watch(picked, () => ((model.value = named()), (typing.value = false)))
// A refused choice gives way to the one that holds, once the request is over.
watch(() => props.disabled, (busy) => !busy && !typing.value && (model.value = named()))

const providerName = computed({
    get: () => (provider.value ? key(provider.value.runtime, provider.value.provider) : ''),
    set: (value: string) => (picked.value = value),
})
/** The model chosen or running that the provider's own list lacks. */
const listed = computed(() => {
    const e = props.current ?? props.running
    const own = e && key(e.runtime, e.provider) === providerName.value && !provider.value?.models.some((m) => m.name === e.model)
    return own ? e.model : ''
})
const options = computed(() => [
    ...(provider.value?.models ?? []).map((m) => ({ value: m.name, name: m.name, note: m.note || undefined })),
    // A project's own model that is in no list is offered as it is.
    ...(listed.value ? [{ value: listed.value, name: listed.value }] : []),
    { value: OTHER, name: OTHER },
])

function save(name: string) {
    if (!name || !provider.value) return
    emit('choose', { runtime: provider.value.runtime, provider: provider.value.provider, model: name })
}
function chosen(value: string) {
    typing.value = value === OTHER
    if (value !== OTHER) save(value)
}
</script>

<template>
    <div class="model-choice">
        <Dropdown :id="id + '-provider'" v-model="providerName" label="Provider" :options="providers.map((p) => ({ value: key(p.runtime, p.provider), name: p.title }))" :disabled="disabled" />
        <Dropdown :id="id + '-model'" v-model="model" label="Model" :options="options" :placeholder="placeholder ?? 'Choose a model'" :disabled="disabled" @change="chosen" />
        <form v-if="typing" class="model-typed" @submit.prevent="save(typed.trim())">
            <input :id="id + '-name'" v-model="typed" type="text" class="field" aria-label="Name of the model" placeholder="Name of the model" autocomplete="off" spellcheck="false" />
            <button type="submit" class="btn" :disabled="disabled || !typed.trim()">Use</button>
        </form>
    </div>
</template>
