<script setup lang="ts">
/** The account whose token a program holds for the tracker. Nothing is typed here, and Reel keeps nothing of it. */
import { ask } from '../actions'
import { lent } from '../board'
import { useStep, type TrackerWords } from '../boardSetup'
import SettingRow from './SettingRow.vue'

const props = defineProps<{ to: (step: string) => string; words: TrackerWords }>()
/** Whose it is, "" until the tracker has said so. */
const as = defineModel<string>({ required: true })

const looking = useStep()
async function look() {
    as.value = ''
    const got = await looking.step(ask<{ as: string; error: string }>(props.to('/account')))
    if (got && !got.error) as.value = got.as
}
void look()
</script>

<template>
    <SettingRow name="Your account" :refusal="looking.failed.value">
        <p v-if="looking.busy.value" class="c2" role="status">Asking {{ words.program }} and {{ words.name }}</p>
        <button v-else-if="looking.failed.value" type="button" class="btn" @click="look">Look again</button>
        <template v-else>{{ as }}, from {{ words.program }}</template>
        <template #means>{{ lent(words.address) }}</template>
    </SettingRow>
</template>
