<script setup lang="ts">
/** Names of files, the first few of them. A name is data: it is shown as the text it is. */
defineProps<{ names: string[] }>()
const few = 5
</script>

<template>
    <template v-for="(name, i) in names.slice(0, few)" :key="name"><template v-if="i">, </template><code>{{ name }}</code></template><template v-if="names.length > few"> and {{ names.length - few }} more</template>
</template>
