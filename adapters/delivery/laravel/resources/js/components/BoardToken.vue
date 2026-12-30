<script setup lang="ts">
/** The person's token for the tracker of a board they allowed: whose it is, and where to give another one. That of a program is only looked at. */
import { Link } from '@inertiajs/vue3'
import { computed, ref, watch } from 'vue'
import { ask, useAction } from '../actions'
import { lent, type BoardHTTP } from '../board'
import { savedOn } from '../format'
import SettingRow from './SettingRow.vue'

const props = defineProps<{ address: string; digest: string; http: BoardHTTP }>()
const emit = defineEmits<{ changed: [] }>()
const { busy, refusal, post } = useAction()

/** What the tracker says of the saved token now. Until it answers, whose it was when it was saved stands here. */
const now = ref<{ as: string; error: string } | null>(null)
let question = 0
async function whose() {
    const mine = ++question
    now.value = null
    if (!props.http.from && props.http.token.state !== 'saved') return
    let answer = { as: '', error: 'Reel could not ask the tracker. Reload the page to try again.' }
    try {
        answer = await ask(props.address + '/settings/board/token')
    } catch {
        // The words above say it.
    }
    if (mine === question) now.value = answer
}
// Each reading of the board brings a new one.
watch(() => props.http, whose, { immediate: true })
const as = computed(() => now.value?.as || (now.value?.error ? '' : props.http.token.as))

// What was typed leaves the page with the request and is kept nowhere.
const token = ref('')
const replacing = ref(false)
const said = ref('')
const kept = computed(() => props.http.token.state === 'saved' && !replacing.value)
function save() {
    const password = token.value
    token.value = ''
    said.value = ''
    post(props.address + '/settings/board/token', { digest: props.digest, password }, {
        onError: (errors) => (said.value = errors.tracker_token ?? ''),
        onSuccess: () => ((replacing.value = false), emit('changed')),
    })
}
</script>

<template>
    <table class="set-table">
        <tbody>
            <SettingRow name="Your token" :refusal="said || refusal">
                <template v-if="http.from">
                    From {{ http.from }}<template v-if="as">, as {{ as }}</template>
                    <template v-if="now?.error">
                        <p class="tone-fail" role="alert">{{ now.error }}</p>
                        <span class="line"><button type="button" class="btn" @click="whose">Look again</button></span>
                    </template>
                </template>
                <template v-else-if="kept">
                    Saved {{ savedOn(http.token.saved!) }}<template v-if="as">, as {{ as }}</template>
                    <span class="line"><button type="button" class="btn" @click="replacing = true">Replace</button></span>
                    <p v-if="now?.error" class="tone-fail" role="alert">{{ now.error }}</p>
                </template>
                <form v-else class="line" @submit.prevent="save">
                    <input v-model="token" type="password" class="field" placeholder="Token" :aria-label="'Token for ' + http.address" autocomplete="off" />
                    <button type="submit" class="btn primary" :disabled="busy || token === ''">Save</button>
                    <button v-if="replacing" type="button" class="btn" @click="(replacing = false), (token = '')">Keep the old one</button>
                </form>
                <template #means>
                    <span v-if="http.from">{{ lent(http.address) }}</span>
                    <span v-else-if="http.token.reason">{{ http.token.reason }}</span>
                    <span v-else-if="kept">Kept in the Keychain and never shown here. <Link :href="address + '/machine'">This Mac</Link> takes it out.</span>
                    <span v-else>Without a token no card is read or moved. It may do more than Reel does with it: where the tracker lets you choose, give it no more rights than these requests need. Reel asks the tracker whose it is, then keeps it in the Keychain.</span>
                    <span v-if="http.token.others?.length"> There is one token for each address, so another one serves these projects too: {{ http.token.others.join(', ') }}.</span>
                </template>
            </SettingRow>
        </tbody>
    </table>
</template>
