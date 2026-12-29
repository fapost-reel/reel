<script setup lang="ts">
/** The section of This Mac for the messages to a team: the person's own token of Slack. */
import { computed, ref } from 'vue'
import { useAction } from '../actions'
import { slackApp, slackScopes } from '../channel'
import { day } from '../format'
import type { Bot } from '../settings'
import NoData from './NoData.vue'
import SettingRow from './SettingRow.vue'

const props = defineProps<{ slack: Bot }>()
const { busy, refusal, post } = useAction()

const looks = 'Reel also looks through the channel each project names for messages that name you, and keeps their links to pull requests, never their text.'

// What was typed leaves the page with the request and is kept nowhere.
const token = ref('')
const replacing = ref(false)
const said = ref('')
const kept = computed(() => props.slack.state === 'saved' && !replacing.value)
function send(path: string, data: Record<string, unknown>) {
    said.value = ''
    post(path, data, { onError: (errors) => (said.value = errors.slack_token ?? ''), onSuccess: () => (replacing.value = false) })
}
function save() {
    const password = token.value
    token.value = ''
    send('/machine/slack/token', { password })
}
</script>

<template>
    <section aria-labelledby="slack">
        <h2 id="slack">Messages to your team</h2>
        <table class="set-table">
            <tbody>
                <SettingRow name="Slack" :refusal="said || refusal">
                    <NoData v-if="slack.state === 'unknown'" :why="slack.reason" />
                    <template v-else-if="kept">
                        Saved {{ day(slack.saved!) }} {{ new Date(slack.saved!).getFullYear() }}
                        <span class="line">
                            <button type="button" class="btn" @click="replacing = true">Replace</button>
                            <button type="button" class="btn danger" :disabled="busy" @click="send('/machine/slack/remove', {})">Remove</button>
                        </span>
                    </template>
                    <form v-else class="line" @submit.prevent="save">
                        <input v-model="token" type="password" class="field" placeholder="User OAuth Token" aria-label="User OAuth Token of Slack" autocomplete="off" />
                        <button type="submit" class="btn primary" :disabled="busy || token === ''">Save</button>
                        <button v-if="replacing" type="button" class="btn" @click="(replacing = false), (token = '')">Keep the old one</button>
                    </form>
                    <template #means>
                        <span v-if="slack.state === 'unreadable'">{{ slack.reason }}</span>
                        <span v-else-if="kept">Kept in the Keychain and never shown here. "Remove" takes it off this Mac only: take it back in Slack too, in the settings of the app. {{ looks }}</span>
                        <span v-else-if="slack.state !== 'unknown'">
                            Reel writes to the channel a project names as you, each message only after your "Send". {{ looks }}
                            <a :href="slackApp" target="_blank" rel="noreferrer">Make a Slack app</a>, install it and paste its User OAuth Token, which begins with xoxp-.
                            It may write as you wherever you can and read what you read: {{ slackScopes.join(', ') }}.
                        </span>
                    </template>
                </SettingRow>
            </tbody>
        </table>
    </section>
</template>
