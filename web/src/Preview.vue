<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from "vue";
import type { Keys, Scene, Str } from "./api";
import { t } from "./i18n";
import { check } from "./message";

const props = defineProps<{ url: string; keys: Keys["preview"]; locale: string; strings: Str[]; syntax: "icu" | "vue-i18n"; selected: string; usages: { file: string }[]; draft?: string }>();
const emit = defineEmits<{ visible: [Set<string>]; pick: [string[]] }>();

const frame = ref<HTMLIFrameElement>();
const stage = ref<HTMLElement>();
const ready = ref(false);
const slow = ref(false);
let patience: ReturnType<typeof setTimeout> | undefined;
const routes = ref<string[]>([]);
const visible = ref(new Set<string>());
const sceneId = ref("");
const picking = ref(false);
const phone = ref(innerWidth < 600);
const size = ref({ w: 1000, h: 600 });

// The app is laid out at a real screen's width and scaled to fit, so what
// translators see wraps where it does for users.
const width = computed(() => (phone.value ? 390 : Math.max(1280, size.value.w)));
const scale = computed(() => Math.min(1, size.value.w / width.value));

const scenes = computed<Scene[]>(() => (props.keys.scenes.length ? props.keys.scenes : routes.value.map(p => ({ id: p, title: p, group: t("preview.pages"), path: p }))));
const withKey = computed(() => (props.keys.keys[props.selected] ?? []).map(id => scenes.value.find(s => s.id === id)).filter(s => !!s));
const groups = computed(() => {
  const out = new Map<string, Scene[]>();
  for (const s of scenes.value) if (!s.match) out.set(s.group, [...(out.get(s.group) ?? []), s]);
  return out;
});

// Our own previews are sandboxed, so they have no origin to name. A project's own
// deployment does.
const external = computed(() => props.url.startsWith("http"));
const target = computed(() => (external.value ? props.url : "*"));
// The demo is a folder of files, which not every host lets a sandbox read.
const sandbox = import.meta.env.MODE === "demo" ? "allow-scripts allow-same-origin" : "allow-scripts allow-forms";
const post = (m: unknown) => frame.value?.contentWindow?.postMessage(JSON.parse(JSON.stringify(m)), target.value);
const usable = (s: Str) => s.value && !s.issues?.some(i => i.error);

function sendAll() {
  const messages: Record<string, string> = {};
  for (const s of props.strings) if (usable(s)) messages[s.key] = s.value!;
  post({ type: "ht:messages", locale: props.locale, messages });
}
function sendOne() {
  const s = props.strings.find(x => x.key === props.selected);
  if (!s) return;
  const v = props.draft ?? (usable(s) ? s.value : null);
  if (v && check(s.source, v, props.syntax).some(i => i.error)) return;
  post({ type: "ht:message", key: s.key, value: v });
}
function open(scene: Scene) {
  sceneId.value = scene.id;
  post({ type: "ht:show", scene: scene.match ? JSON.parse(JSON.stringify(scene).replaceAll("{key}", props.selected)) : scene });
}
const elsewhere = ref(false);
function follow() {
  if (!ready.value) return;
  const onScreen = visible.value.has(props.selected) && !scenes.value.find(s => s.id === sceneId.value)?.match;
  elsewhere.value = !onScreen && !withKey.value.length;
  if (!onScreen && withKey.value[0]) open(withKey.value[0]);
  focus();
}
function focus() {
  const owners = props.usages.filter(u => u.file.endsWith(".vue")).map(u => {
    const path = u.file.replace(/\.vue$/, "").split("/");
    return { name: path.at(-1), label: path.slice(path.lastIndexOf("components") + 1).slice(-3).join("/") };
  });
  post({ type: "ht:focus", key: props.selected, owners });
}

let moving: ReturnType<typeof setTimeout> | undefined;
watch(() => props.selected, () => { clearTimeout(moving); moving = setTimeout(follow, 120); }); // no flicker while arrowing through
watch(() => [props.draft, props.selected], sendOne);
watch(() => props.strings, sendAll);
watch(picking, on => post({ type: "ht:picking", on }));

function receive(e: MessageEvent) {
  if (e.source !== frame.value?.contentWindow || (target.value !== "*" && e.origin !== target.value)) return;
  const m = e.data ?? {};
  if (m.type === "ht:ready") {
    const again = ready.value; // it reloaded to show the screen that was asked for
    ready.value = true;
    routes.value = m.routes ?? [];
    sendAll();
    sendOne();
    if (again) focus();
    else follow();
  } else if (m.type === "ht:visible") {
    visible.value = new Set(m.keys);
    if (visible.value.has(props.selected)) elsewhere.value = false;
    emit("visible", visible.value);
  } else if (m.type === "ht:pick") {
    picking.value = false;
    emit("pick", m.keys);
  }
}
const ro = new ResizeObserver(([e]) => { size.value = { w: e!.contentRect.width, h: e!.contentRect.height }; });
onMounted(() => { patience = setTimeout(() => { slow.value = true; }, 12000); addEventListener("message", receive); ro.observe(stage.value!); });
onUnmounted(() => { clearTimeout(patience); removeEventListener("message", receive); ro.disconnect(); });
function choose(e: Event) {
  const s = scenes.value.find(x => x.id === (e.target as HTMLSelectElement).value);
  if (s) open(s);
}
</script>

<template>
  <section class="preview" :aria-label="t('preview.title')">
    <div class="tools">
      <select :value="sceneId" :aria-label="t('preview.screen')" @change="choose">
        <option value="" disabled>{{ t("preview.choose") }}</option>
        <optgroup v-if="withKey.length" :label="t('preview.shows_text')"><option v-for="s in withKey" :key="s.id" :value="s.id">{{ s.title }}</option></optgroup>
        <optgroup v-for="[g, list] in groups" :key="g" :label="g"><option v-for="s in list" :key="s.id" :value="s.id">{{ s.title }}</option></optgroup>
      </select>
      <button :aria-pressed="picking" :title="t('preview.pick_hint')" @click="picking = !picking">{{ t("preview.pick") }}</button>
      <button :aria-pressed="phone" @click="phone = !phone">{{ t("preview.phone") }}</button>
      <span v-if="ready && elsewhere" class="quiet">{{ t("preview.not_shown") }}</span>
    </div>
    <div ref="stage" class="stage">
      <p v-if="!ready" class="quiet">{{ slow ? t("preview.slow") : t("preview.starting") }}</p>
      <iframe ref="frame" :class="{ starting: !ready }" :title="t('preview.title')" :src="external ? url + '/' : url" :sandbox="external ? undefined : sandbox"
        :style="{ width: width + 'px', height: size.h / scale + 'px', transform: `scale(${scale})`, marginInlineStart: phone ? (size.w - width * scale) / 2 + 'px' : 0 }"></iframe>
    </div>
  </section>
</template>
