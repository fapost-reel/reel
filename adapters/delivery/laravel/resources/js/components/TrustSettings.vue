<script setup lang="ts">
import { router } from '@inertiajs/vue3'
import { ref } from 'vue'
import { tell } from '../actions'
import type { Project } from '../types'
import SettingRow from './SettingRow.vue'
import TrustAsk from './TrustAsk.vue'

/** The answer about the project, and the changing of it. */
const props = defineProps<{ project: Project; address?: string | null }>()

const busy = ref(false)
const refusal = ref('')

async function stop() {
    if (busy.value) return
    busy.value = true
    refusal.value = ''
    try {
        const got = await tell<{ error: string }>('/trust', new AbortController().signal, { project: props.project.id, yes: false })
        refusal.value = got.error
        router.reload()
    } catch {
        refusal.value = 'Reel does not answer; nothing is known to have changed.'
    } finally {
        busy.value = false
    }
}
</script>

<template>
    <section id="trust" aria-labelledby="trust-settings">
        <h2 id="trust-settings">Trust</h2>
        <table class="set-table">
            <tbody>
                <SettingRow name="This project">
                    <template v-if="project.trust === 'yes'">
                        <span>Trusted</span>
                        <span class="actions"><button type="button" class="btn" :disabled="busy" @click="stop">Stop trusting</button></span>
                        <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
                    </template>
                    <TrustAsk v-else :project="project.id" :path="project.path" :address="address" :trust="project.trust ?? ''" @answered="router.reload()" />
                    <template #means>In a trusted project Reel runs its scripts, follows its instructions and asks nothing about its files. Without a yes nothing starts: the autopilot is switched off, runs pause after their stage, conversations close, and nothing is merged or sent.</template>
                </SettingRow>
            </tbody>
        </table>
    </section>
</template>
