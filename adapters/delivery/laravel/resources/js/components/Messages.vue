<script setup lang="ts">
/** The section of This Mac for the messages to the person: macOS and their own Telegram bot. */
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { tell, useAction } from '../actions'
import { minutes, moment, savedOn } from '../format'
import type { Bot, Messages } from '../settings'
import { reload } from '../socket'
import Icon from './Icon.vue'
import NoData from './NoData.vue'
import SettingRow from './SettingRow.vue'

const props = defineProps<{ notices: Messages; bot: Bot }>()

// Each request says under its own row why it was not taken.
const said = ref<Record<string, string>>({})
const { busy, refusal, post } = useAction()

function send(path: string, data: Record<string, unknown>, field: string, done?: () => void) {
    said.value = {}
    post(path, data, {
        onError: (errors) => (said.value = { [field]: errors[field] ?? 'Nothing was done.' }),
        onSuccess: done,
    })
}

// A refusal of a field stands under its own row; what failed with no field to name stands under the
// first one.
const elsewhere = computed(() => (Object.keys(said.value).length > 0 ? '' : refusal.value))

const set = (name: string, on: boolean) => send('/machine/notices', { name, value: on ? 'on' : 'off' }, 'notices')

// What was typed leaves the page with the request and is kept nowhere.
const token = ref('')
const replacing = ref(false)
function save() {
    const password = token.value
    token.value = ''
    send('/machine/telegram/token', { password }, 'telegram_token', () => (replacing.value = false))
}

const changing = ref(false)
const typed = ref('')
const found = ref<{ id: string; name: string }[] | null>(null)
function use(chat: string, name: string) {
    send('/machine/telegram/chat', { chat, name }, 'telegram_chat', () => {
        changing.value = false
        found.value = null
        typed.value = ''
    })
}

// These answer in JSON: they change nothing on the page.
const asking = ref('')
const failed = ref<Record<string, string>>({})
const done = ref('')
// Leaving ends what waits: a browser may keep a page it left, with its requests, for the way back.
let away: AbortController | undefined
const leave = () => away?.abort()
onMounted(() => window.addEventListener('pagehide', leave))
onBeforeUnmount(() => {
    window.removeEventListener('pagehide', leave)
    leave()
})

async function request<T extends { error: string }>(path: string, field: string): Promise<T | null> {
    asking.value = field
    failed.value = {}
    done.value = ''
    const { signal } = (away = new AbortController())
    try {
        const answer = await tell<T>(path, signal)
        if (answer.error) failed.value = { [field]: answer.error }
        return answer
    } catch {
        if (signal.aborted) return null
        failed.value = { [field]: 'Reel does not answer; nothing is known to have been sent.' }
        return null
    } finally {
        asking.value = ''
    }
}

async function find() {
    const answer = await request<{ chats: { id: string; name: string }[]; error: string }>('/machine/telegram/chats', 'chats')
    found.value = answer && !answer.error ? answer.chats : null
}

async function test(path: string, field: string) {
    const answer = await request(path, field)
    if (!answer || answer.error) return
    done.value = field
    // A refusal from before this test is said no more.
    if (field === 'mac') await reload(['notices'])
}

const chosen = computed(() => props.notices.chat.id !== '' && !changing.value)
const capital = (text: string) => text.charAt(0).toUpperCase() + text.slice(1).replace(/\.$/, '') + '.'
</script>

<template>
    <section aria-labelledby="messages">
        <h2 id="messages">Notifications</h2>
        <p v-if="!notices.reason" class="set-note c3">For every project on this Mac. Each one is saved as soon as you change it.</p>
        <p v-if="notices.reason" class="set-note c2">{{ notices.reason }}</p>
        <table v-else class="set-table">
            <tbody>
                <SettingRow name="On this Mac" :refusal="said.notices ?? failed.mac ?? elsewhere">
                    <span class="seg" role="group" aria-label="Notifications on this Mac">
                        <button type="button" :aria-pressed="notices.mac" :disabled="busy" @click="set('mac', true)">On</button>
                        <button type="button" :aria-pressed="!notices.mac" :disabled="busy" @click="set('mac', false)">Off</button>
                    </span>
                    {{ ' ' }}<button type="button" class="btn" :disabled="asking !== ''" @click="test('/machine/mac/test', 'mac')">Show a test</button>
                    <p v-if="done === 'mac'" class="c2" role="status">Given to macOS.</p>
                    <p v-if="notices.desktop && !failed.mac" class="tone-fail">{{ moment(notices.desktop.at) }}. {{ capital(notices.desktop.reason) }}</p>
                    <template #means>A macOS notification when a run waits for you or your review is asked for. The first time macOS asks whether Reel may show them. If the test does not appear, look in System Settings, Notifications.</template>
                </SettingRow>

                <SettingRow name="Telegram bot" :refusal="said.telegram_token">
                    <NoData v-if="bot.state === 'unknown'" :why="bot.reason" />
                    <template v-else-if="bot.state === 'saved' && !replacing">
                        Saved {{ savedOn(bot.saved!) }}
                        <span class="line">
                            <button type="button" class="btn" @click="replacing = true">Replace</button>
                            <button type="button" class="btn danger" :disabled="busy" @click="send('/machine/telegram/remove', {}, 'telegram_token')">Remove</button>
                        </span>
                    </template>
                    <form v-else class="line" @submit.prevent="save">
                        <input v-model="token" type="password" class="field" placeholder="Bot token" aria-label="Bot token" autocomplete="off" />
                        <button type="submit" class="btn primary" :disabled="busy || token === ''">Save</button>
                        <button v-if="replacing" type="button" class="btn" @click="(replacing = false), (token = '')">Keep the old one</button>
                    </form>
                    <template #means>
                        <span v-if="bot.state === 'unreadable'">{{ bot.reason }}</span>
                        <span v-else-if="bot.state === 'saved' && !replacing">Kept in the Keychain and never shown here.</span>
                        <span v-else>Make a bot with @BotFather in Telegram and paste its token. It is kept in the Keychain and never shown again.</span>
                    </template>
                </SettingRow>

                <SettingRow name="Chat" :refusal="said.telegram_chat ?? failed.chats ?? failed.telegram">
                    <span v-if="bot.state !== 'saved'" class="c3">Save the bot first</span>
                    <template v-else-if="chosen">
                        {{ notices.chat.name || notices.chat.id }}
                        <span class="line">
                            <button type="button" class="btn" @click="changing = true">Change</button>
                            <button type="button" class="btn" :disabled="asking !== ''" @click="test('/machine/telegram/test', 'telegram')">Send a test</button>
                        </span>
                        <p v-if="done === 'telegram'" class="c2" role="status">Sent.</p>
                    </template>
                    <template v-else>
                        <button type="button" class="btn" :disabled="asking !== ''" @click="find">Find my chat</button>
                        <ul v-if="found" class="chats">
                            <li v-for="chat in found" :key="chat.id" class="line">
                                <span>{{ chat.name }}</span>
                                <button type="button" class="btn" :disabled="busy" @click="use(chat.id, chat.name)">Use</button>
                            </li>
                            <li v-if="found.length === 0" class="c3">No chat wrote to the bot yet.</li>
                        </ul>
                        <form class="line" @submit.prevent="use(typed, '')">
                            <input v-model="typed" type="text" class="field" placeholder="Chat id" aria-label="Chat id" autocomplete="off" />
                            <button type="submit" class="btn" :disabled="busy || typed === ''">Use</button>
                        </form>
                    </template>
                    <template #means>
                        <span v-if="bot.state === 'saved' && !chosen">Send your bot any message, then press the button and choose yourself. A chat id can be typed too.</span>
                        <span v-else>Where the messages go.</span>
                    </template>
                </SettingRow>

                <SettingRow v-if="notices.telegram && notices.chat.id" name="Last message">
                    <span class="status" :class="notices.telegram.state === 'failed' ? 'tone-fail' : 'tone-unknown'">
                        <Icon :name="notices.telegram.state === 'failed' ? 'failed' : 'unknown'" />{{ notices.telegram.state === 'failed' ? 'Did not go out' : 'Not known to have gone out' }}
                    </span>
                    <p class="c2">{{ minutes(Date.parse(notices.telegram.at)) }}, {{ notices.telegram.where }}</p>
                    <template #means>{{ capital(notices.telegram.reason) }} Reel tries once and does not repeat. This line goes away with the next message that gets through.</template>
                </SettingRow>

                <SettingRow name="Runs of the autopilot">
                    <span class="seg" role="group" aria-label="Telegram messages about runs of the autopilot">
                        <button type="button" :aria-pressed="notices.autopilot" :disabled="busy" @click="set('autopilot', true)">On</button>
                        <button type="button" :aria-pressed="!notices.autopilot" :disabled="busy" @click="set('autopilot', false)">Off</button>
                    </span>
                    <template #means>Telegram tells when one waits for you, fails or ends, and what the autopilot decided without you.</template>
                </SettingRow>
                <SettingRow name="Runs you start">
                    <span class="seg" role="group" aria-label="Telegram messages about runs you start">
                        <button type="button" :aria-pressed="notices.manual" :disabled="busy" @click="set('manual', true)">On</button>
                        <button type="button" :aria-pressed="!notices.manual" :disabled="busy" @click="set('manual', false)">Off</button>
                    </span>
                    <template #means>The same for a run you started by hand.</template>
                </SettingRow>
            </tbody>
        </table>
    </section>
</template>
