<script setup lang="ts">
/** The section of This Mac for the tokens of trackers that are asked over HTTP. They are given in the settings of a project. */
import { ref } from 'vue'
import { useAction } from '../actions'
import type { KeptTracker } from '../board'
import { savedOn } from '../format'
import SettingRow from './SettingRow.vue'

defineProps<{ trackers: KeptTracker[] }>()
const { busy, refusal, post } = useAction()

/** The row that was pressed last, with why its token was not taken out. */
const pressed = ref({ address: '', said: '' })
function remove(address: string) {
    pressed.value = { address, said: '' }
    post('/machine/trackers/remove', { address }, { onError: (errors) => (pressed.value.said = errors.tracker_token ?? '') })
}
</script>

<template>
    <section v-if="trackers.length" aria-labelledby="trackers">
        <h2 id="trackers">Tokens of trackers</h2>
        <table class="set-table">
            <tbody>
                <SettingRow v-for="t in trackers" :key="t.address" :name="t.address" :refusal="pressed.address === t.address ? pressed.said || refusal : ''">
                    <template v-if="t.saved">Saved {{ savedOn(t.saved) }}<template v-if="t.as">, as {{ t.as }}</template></template>
                    <span v-else class="tone-fail">Cannot be told</span>
                    <span class="line"><button type="button" class="btn danger" :disabled="busy" :aria-label="'Remove the token for ' + t.address" @click="remove(t.address)">Remove</button></span>
                    <template #means>
                        <span v-if="t.reason">{{ t.reason + ' ' }}</span>
                        <span>{{ t.projects.length ? 'It moves the cards of ' + t.projects.join(', ') + '.' : 'No project uses it now.' }} "Remove" takes it off this Mac only: take it back there too.</span>
                    </template>
                </SettingRow>
            </tbody>
        </table>
    </section>
</template>
