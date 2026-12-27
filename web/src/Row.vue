<script setup lang="ts">
import type { Str } from "./api";
import { dir, intlTag } from "./state";

defineProps<{ s: Str; locale: string; drafts: Map<string, string>; approvals: boolean }>();
</script>

<template>
  <button class="row">
    <span>{{ s.source }}</span>
    <span class="tr" :lang="intlTag(locale)" :dir="s.value || drafts.has(s.key) ? dir(locale) : undefined">{{ drafts.get(s.key) ?? s.value ?? "" }}</span>
    <i v-if="drafts.has(s.key)" class="mark draft">Draft</i>
    <i v-else-if="s.conflict" class="mark">To settle</i>
    <i v-else-if="s.issues?.some(i => i.error)" class="mark bad">Broken</i>
    <i v-else-if="approvals && s.pending && !s.approvedBy" class="mark">To review</i>
    <i v-else-if="!s.value" class="mark">To do</i>
    <i v-else-if="s.sourceAt !== undefined" class="mark">Outdated</i>
  </button>
</template>
