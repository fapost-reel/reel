<script setup lang="ts">
/**
 * "Start at login" in "Reel itself": whether macOS starts this Reel when the person logs in and after a crash, and the
 * press that turns it on or off. Signing in stays `reel serve`'s: nobody is signed in after such a start.
 */
import { computed, ref } from 'vue'
import { tell } from '../actions'
import { moment } from '../format'
import type { Login } from '../settings'
import { reload } from '../socket'
import SettingRow from './SettingRow.vue'

const props = defineProps<{ login: Login; here?: string[] }>()

/** What only a start at login misses: what this Reel misses too is told in the list of programs. */
const missing = computed(() => (props.login.missing ?? []).filter((name) => !props.here?.includes(name)))

const busy = ref(false)
const refusal = ref('')

/** The press there is: none where it cannot be told, or where there is nothing to start. */
const press = computed(() => {
    if (props.login.unknown) return null
    if (props.login.on) return { on: false, label: 'Turn off' }
    return props.login.builds ? { on: true, label: 'Turn on' } : null
})

async function set(on: boolean) {
    busy.value = true
    refusal.value = ''
    try {
        refusal.value = (await tell<{ message: string }>('/reel/login', AbortSignal.timeout(60_000), { on })).message
    } catch {
        refusal.value = 'Reel does not answer; nothing is known to have changed.'
    }
    await reload(['login'])
    busy.value = false
}
</script>

<template>
    <SettingRow name="Start at login" :refusal="refusal">
        <span v-if="login.unknown">Not known</span>
        <span v-else-if="!login.on">Off.</span>
        <span v-else-if="login.folder">On for <code>{{ login.folder }}</code></span>
        <span v-else>On.</span>
        <p v-if="press">
            <button type="button" class="btn" :disabled="busy" @click="set(press.on)">{{ press.label }}</button>
        </p>
        <template #means>
            <template v-if="login.unknown">{{ login.unknown }}</template>
            <template v-else-if="!login.on && login.mine">This Reel goes on until it stops or you log out, and does not come back.</template>
            <template v-else-if="!login.on && !login.builds">Only a Reel with builds can: run <code>make stable</code> in Reel’s own repository.</template>
            <template v-else-if="!login.on">
                Reel starts when you log in to this Mac and comes back after a crash. <code>reel serve</code> opens its page. Turning it on puts a file
                into <code>~/Library/LaunchAgents</code> and a copy of this program into <code>~/Library/Application Support/Reel Login</code>, and macOS
                tells you of a new background item. Turning it off removes both.
            </template>
            <template v-else>
                <template v-if="login.broken">What it starts is not whole. Turn it off and on.</template>
                <template v-else-if="login.folder">It starts the Reel of that folder, not this one.</template>
                <template v-else-if="login.mine">It comes back after a crash.<template v-if="login.pending"> What was changed since it started holds from your next login.</template></template>
                <template v-else-if="login.loaded === 'no'">macOS does not start it. Allow it in System Settings, General, Login Items &amp; Extensions, then turn it off and on.</template>
                <template v-else>From your next login; this one was started by hand and does not come back after a crash.<template v-if="login.loaded === 'unknown'"> Whether macOS has it loaded cannot be told.</template></template>
                {{ ' ' }}<code>reel serve</code> opens its page.<template v-if="login.commit"> It starts the program of <code>{{ login.commit }}</code>, until it is turned on again.</template>
            </template>
            <template v-if="!login.unknown">
                <span v-if="missing.length"> Not found by a Reel started at login: {{ missing.join(', ') }}. Run <code>reel login on</code> in a terminal that finds them.</span>
                <span v-if="login.leftOut?.length"> Left out, since it may hold a password: {{ login.leftOut.join(', ') }}. A Reel started at login goes without it.</span>
                <span v-if="login.gaveUp"> It gave up after too many starts that did not end well, until your next login.</span>
                <span v-if="login.failure"> Last failure, {{ moment(login.failure.at) }}: {{ login.failure.why }}. The log is <code>{{ login.log }}</code>.</span>
            </template>
        </template>
    </SettingRow>
</template>
