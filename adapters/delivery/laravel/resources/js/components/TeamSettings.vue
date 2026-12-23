<script setup lang="ts">
import type { Team } from '../settings'
import Icon from './Icon.vue'

/** What the team's file sets. It is shown and not changed here. */
defineProps<{
    team: Team
    /** Why git.base_branch holds runs back, which only GitHub could tell; "" when it does not. */
    base: string
}>()
</script>

<template>
    <section aria-labelledby="team-settings">
        <h2 id="team-settings">Team settings</h2>
        <p v-if="team.holds || base" class="banner fails set-holds">
            <Icon name="failed" class="tone-fail" /><span class="banner-text">{{ team.holds || base }}</span>
        </p>
        <p v-if="team.state === 'unreadable'" class="set-note tone-fail" role="alert">{{ team.reason }}</p>
        <template v-else>
            <p v-if="team.state === 'absent'" class="set-note">There is no <code>.ai/config.yaml</code> yet. Reel uses its defaults.</p>
            <table class="set-table">
                <tbody>
                    <tr v-for="row in team.rows" :key="row.key">
                        <th scope="row"><code>{{ row.key }}</code></th>
                        <td class="set-value">{{ row.value }} <span v-if="!row.set" class="tag">default</span></td>
                        <td class="set-means c2">{{ row.means }}</td>
                    </tr>
                </tbody>
            </table>
        </template>
        <p v-if="team.commit" class="set-note c3">
            The same for everybody who works on the project, read from <code>.ai/config.yaml</code> at commit <code>{{ team.commit.slice(0, 10) }}</code>.
            To change one, edit the file and commit it.
        </p>
    </section>
</template>
