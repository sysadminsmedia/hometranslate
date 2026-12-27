<script setup lang="ts">
import type { Str } from "./api";
import { t } from "./i18n";
import { dir, intlTag } from "./locale";

defineProps<{ s: Str; locale: string; drafts: Map<string, string>; approvals: boolean }>();
</script>

<template>
  <button class="row">
    <span dir="auto">{{ s.source }}</span>
    <span class="tr" :lang="intlTag(locale)" :dir="s.value || drafts.has(s.key) ? dir(locale) : undefined">{{ drafts.get(s.key) ?? s.value ?? "" }}</span>
    <i v-if="drafts.has(s.key)" class="mark draft">{{ t("filters.draft") }}</i>
    <i v-else-if="s.conflict" class="mark">{{ t("filters.conflict") }}</i>
    <i v-else-if="s.issues?.some(i => i.error)" class="mark bad">{{ t("filters.broken") }}</i>
    <i v-else-if="approvals && s.pending && !s.approvedBy" class="mark">{{ t("filters.review") }}</i>
    <i v-else-if="!s.value" class="mark">{{ t("filters.todo") }}</i>
    <i v-else-if="s.sourceAt !== undefined" class="mark">{{ t("filters.outdated") }}</i>
  </button>
</template>
