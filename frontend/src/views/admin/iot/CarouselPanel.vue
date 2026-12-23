<template>
  <section
    :aria-label="title"
    aria-roledescription="轮播"
    @pointerenter="hovered = $event.pointerType === 'mouse'"
    @pointerleave="hovered = false"
    @focusin="keyboardFocus = $event.target.matches(':focus-visible')"
    @focusout="keyboardFocus = false"
  >
    <div class="bar">
      <h2>{{ title }}</h2>
      <slot name="meta" />
      <div class="tools">
        <div v-if="pages > 1" class="pager">
          <button :aria-label="title + '上一页'" @click="turn(-1)"><ArrowLeft /></button>
          <span>{{ page + 1 }} / {{ pages }}</span>
          <button :aria-label="title + '下一页'" @click="turn(1)"><ArrowRight /></button>
        </div>
        <slot name="action" />
      </div>
    </div>
    <div ref="viewport" class="viewport">
      <div :key="page" class="batch" :style="{ '--size': size }">
        <slot :rows="rows" />
      </div>
    </div>
  </section>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch, watchEffect } from 'vue'
import { ArrowLeft, ArrowRight } from '@element-plus/icons-vue'

const props = defineProps({
  title: { type: String, required: true },
  items: { type: Array, required: true },
  activeIndex: { type: Number, default: -1 },
})
const viewport = ref()
const capacity = ref(1)
const page = ref(0)
const hovered = ref(false)
const keyboardFocus = ref(false)
const pages = computed(() => Math.max(1, Math.ceil(props.items.length / capacity.value)))
// 在能放下整行的前提下均分各页，减少末页留白。
const size = computed(() =>
  pages.value === 1 ? capacity.value : Math.ceil(props.items.length / pages.value),
)
const rows = computed(() => props.items.slice(page.value * size.value, (page.value + 1) * size.value))

function turn(step) {
  page.value = (page.value + step + pages.value) % pages.value
}
watch(pages, (count) => {
  page.value = Math.min(page.value, count - 1)
})
watch([() => props.activeIndex, size], ([index, count]) => {
  if (index >= 0) page.value = Math.floor(index / count)
})
watchEffect((cleanup) => {
  if (pages.value < 2 || hovered.value || keyboardFocus.value) return
  const timer = setInterval(() => {
    if (!document.hidden) turn(1)
  }, 6000)
  cleanup(() => clearInterval(timer))
})

let observer
onMounted(() => {
  observer = new ResizeObserver(([entry]) => {
    const height = parseFloat(getComputedStyle(entry.target).getPropertyValue('--row-height'))
    capacity.value = Math.max(1, Math.floor(entry.contentRect.height / height))
  })
  observer.observe(viewport.value)
})
onBeforeUnmount(() => observer.disconnect())
</script>

<style scoped>
.bar,
.tools,
.pager {
  display: flex;
  align-items: center;
  color: var(--muted);
  font-size: 13px;
  white-space: nowrap;
}
.bar,
.tools {
  gap: 8px;
}
h2 {
  color: var(--ink);
  font:
    600 16px/24px 'Microsoft YaHei UI',
    sans-serif;
}
.tools {
  margin-left: auto;
}
.pager {
  gap: 2px;
  font-size: 12px;
}
.pager button {
  display: grid;
  place-items: center;
  width: 26px;
  height: 26px;
  background: transparent;
  border: 0;
  border-radius: 6px;
  color: var(--secondary);
  cursor: pointer;
}
.pager svg {
  width: 14px;
  height: 14px;
}
.pager button:hover {
  background: var(--raised);
  color: var(--accent);
}
.viewport {
  flex: 1;
  min-height: 0;
  overflow: hidden;
}
.batch {
  display: grid;
  height: 100%;
  grid-template-rows: repeat(var(--size), minmax(0, 1fr));
  grid-template-columns: minmax(0, 1fr);
}
.batch :deep(.empty) {
  grid-row: 1 / -1;
}
@media (prefers-reduced-motion: no-preference) {
  .batch {
    animation: reveal 320ms ease-out;
  }
  @keyframes reveal {
    from {
      opacity: 0;
      transform: translateY(10px);
    }
  }
}
@media (min-width: 1680px) and (min-height: 960px) {
  h2 {
    font-size: 18px;
  }
  .bar,
  .pager {
    font-size: 14px;
  }
}
</style>
