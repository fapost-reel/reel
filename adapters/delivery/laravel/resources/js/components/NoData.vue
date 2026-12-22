<script setup lang="ts">
withDefaults(defineProps<{ why?: string }>(), { why: 'Reel has no number for this' })
</script>

<template><em class="nod" :title="why">no data</em></template>
