<script setup lang="ts">
import type { Choice } from '../choice'
import { setTheme, theme, type Theme } from '../theme'
import Dropdown from './Dropdown.vue'

const options: Choice<Theme>[] = [
    { value: 'system', name: 'As the system', icon: 'theme' },
    { value: 'light', name: 'Light', icon: 'sun' },
    { value: 'dark', name: 'Dark', icon: 'moon' },
]
</script>

<template>
    <Dropdown compact :model-value="theme" :options="options" label="Theme" title="Theme" @change="setTheme($event)" />
</template>
