<script setup lang="ts">
/** One row of a table of settings: the name, the value and what it means, with a refusal under the value. */
defineProps<{ name: string; field?: string; refusal?: string }>()
</script>

<template>
    <tr>
        <th scope="row"><label v-if="field" :for="field">{{ name }}</label><template v-else>{{ name }}</template></th>
        <td class="set-value">
            <slot />
            <p v-if="refusal" :id="field + '-refusal'" class="tone-fail" role="alert">{{ refusal }}</p>
        </td>
        <td class="set-means c2"><slot name="means" /></td>
    </tr>
</template>
