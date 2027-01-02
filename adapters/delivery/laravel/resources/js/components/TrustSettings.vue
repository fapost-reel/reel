<script setup lang="ts">
import { router } from '@inertiajs/vue3'
import { ref } from 'vue'
import { ask, tell } from '../actions'
import type { Limit } from '../connect'
import { useForge } from '../forge'
import type { Project } from '../types'
import ConnectLimits from './ConnectLimits.vue'
import SettingRow from './SettingRow.vue'
import TrustAsk from './TrustAsk.vue'

/** The answer about the project, and the changing of it. */
const props = defineProps<{ project: Project; address?: string | null }>()

const forge = useForge()
const busy = ref(false)
const refusal = ref('')

/** What will not work here, asked for once a yes is given. */
const limits = ref<Limit[]>([])
const asking = ref(false)
let asks = 0
async function answered(yes: boolean) {
    const mine = ++asks
    limits.value = []
    asking.value = yes
    router.reload()
    if (!yes) return
    let got: Limit[]
    try {
        got = (await ask<{ limits: Limit[] }>(`/connect/limits?path=${encodeURIComponent(props.project.path)}&account=&folder=yes`)).limits
    } catch {
        got = [{ what: 'What this project holds', why: 'Reel does not answer, so nothing was asked.', way: '', unknown: true }]
    }
    if (mine !== asks) return
    limits.value = got
    asking.value = false
}

async function stop() {
    if (busy.value) return
    busy.value = true
    refusal.value = ''
    try {
        const got = await tell<{ error: string }>('/trust', new AbortController().signal, { project: props.project.id, yes: false })
        refusal.value = got.error
        if (got.error) router.reload()
        else void answered(false)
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
                    <TrustAsk v-else :project="project.id" :path="project.path" :address="address" :trust="project.trust ?? ''" @answered="answered" />
                    <template #means>In a trusted project Reel runs its scripts, follows its instructions and asks nothing about its files. Without a yes nothing starts: the autopilot is switched off, runs pause after their stage, conversations close, and nothing is merged or sent.</template>
                </SettingRow>
            </tbody>
        </table>
        <ConnectLimits :limits="limits" :asking="asking ? forge.service : ''" />
    </section>
</template>
