<template>
  <main ref="screenRef" class="data-screen" lang="zh-Hans">
    <header class="screen-header">
      <router-link class="brand" to="/home" aria-label="智享生活首页">
        <img :src="logoIcon" alt="" width="26" height="26" />智享生活
      </router-link>
    </header>
    <section class="page-heading" aria-label="页面标题">
      <router-link class="back-btn" to="/admin">
        <ArrowLeft aria-hidden="true" />
        <span>返回管理后台</span>
      </router-link>
      <div class="title-text">
        <h1>数据大屏</h1>
        <p>社区物联网运行态势总览</p>
      </div>
      <div class="actions heading-actions">
        <time>{{ clock(now) }}</time>
        <button
          class="icon-btn"
          type="button"
          title="刷新数据"
          aria-label="刷新数据"
          :disabled="refreshing"
          @click="reload"
        >
          <Refresh :class="{ spinning: refreshing }" />
        </button>
        <button
          class="icon-btn"
          type="button"
          :title="isFullscreen ? '退出全屏' : '全屏'"
          :aria-label="isFullscreen ? '退出全屏' : '全屏'"
          @click="toggleFullscreen"
        >
          <FullScreen />
        </button>
      </div>
    </section>
    <div class="screen-body">
      <div class="column-side">
        <section class="panel">
          <h2>核心指标</h2>
          <dl class="metrics-grid">
            <div v-for="[label, value] in metrics" :key="label">
              <dt>{{ label }}</dt>
              <dd :class="{ hot: value > 0 && label === '待办告警' }">
                {{ value }}
              </dd>
            </div>
          </dl>
        </section>
        <section class="panel">
          <h2>设备状态</h2>
          <div class="grow">
            <MetricChart v-if="slices.length" :slices="slices" />
            <div class="empty" v-else>暂无设备</div>
          </div>
        </section>
        <section class="panel">
          <div class="heading">
            <h2 class="truncate" :title="selected?.device">{{ selected?.device || '设备' }} 趋势</h2>
            <select v-if="category" v-model="field" aria-label="趋势指标">
              <option v-for="m in category.metrics" :value="m.key" :key="m.key">
                {{ m.label }}（{{ m.unit }}）
              </option>
            </select>
          </div>
          <div class="grow">
            <MetricChart v-if="history.length" compact :rows="history" :metric="metric" />
            <div v-else class="empty">等待设备上报</div>
          </div>
        </section>
      </div>

      <div class="center-column">
        <section class="map-panel" aria-label="社区三维地图">
          <div class="map-space">
            <CommunityScene ref="scene" :devices="devices" :selected="selected" @choose="pick" />
          </div>
        </section>
        <section class="panel focus-panel" aria-label="设备详情">
          <div class="heading">
            <h2 class="truncate" :title="selected?.name">{{ selected?.name || '设备详情' }}</h2>
            <span v-if="selected" class="state" :style="{ '--signal': selected.color }">
              {{ selected.state }}
            </span>
            <router-link :to="{ path: '/admin/iot', query: query(selected), hash: '#devices' }"
              >管理设备<TopRight
            /></router-link>
          </div>
          <template v-if="selected">
            <div class="sub">
              <span class="truncate" :title="selected.device">{{ selected.device }}</span>
              <span>{{ place(selected) }}</span>
              <time title="采集时间">{{ stamp(selected.row?.measured_at) }}</time>
            </div>
            <div class="values">
              <button
                v-for="m in category?.metrics"
                :key="m.key"
                :aria-pressed="field === m.key"
                @click="field = m.key"
              >
                <span>{{ m.label }}</span>
                <strong>{{ selected.row?.values[m.key] ?? '—' }}</strong> {{ m.unit }}
              </button>
            </div>
          </template>
          <div v-else class="empty">{{ ready ? '未选择设备' : status }}</div>
        </section>
      </div>

      <div class="column-side right-panels">
        <CarouselPanel class="panel alerts" title="待办告警" :items="open">
          <template #action>
            <router-link to="/admin/iot#alerts">去处理<TopRight /></router-link>
          </template>
          <template #default="{ rows }">
            <button class="alert row" v-for="e in rows" :key="e.id" @click="locate(e.node)">
              <span class="truncate" :title="e.rule + ' · ' + e.device">
                <b :class="e.recovered_at ? 'ok' : 'hot'">{{ e.rule }}</b> · {{ e.device }}
                <small class="truncate">{{ place(e.node) }}　{{ clock(e.last_at) }} · {{ e.hits }} 次</small>
              </span>
              <span>{{ e.recovered_at ? '待复核' : e.handler ? '处理中' : '定位' }}<ArrowRight /></span>
            </button>
            <div class="empty" v-if="!open.length">
              {{ ready ? '暂无告警' : status }}
            </div>
          </template>
        </CarouselPanel>
        <CarouselPanel
          class="panel points"
          title="设备点位"
          :items="devices"
          :active-index="devices.indexOf(selected)"
        >
          <template #meta>{{ devices.length }} 台</template>
          <template #default="{ rows }">
            <button
              v-for="d in rows"
              :key="key(d)"
              class="device row"
              :aria-pressed="key(selected) === key(d)"
              @click="locate(d)"
              :title="d.device + ' · ' + d.name + ' · ' + place(d)"
            >
              <span class="truncate">{{ d.device }}</span>
              <span>{{ place(d) }}</span>
              <span class="state" :style="{ '--signal': d.color }">{{ d.state }}</span>
            </button>
            <div v-if="!devices.length" class="empty">{{ ready ? '暂无设备' : status }}</div>
          </template>
        </CarouselPanel>
      </div>
    </div>
  </main>
</template>

<script setup>
import { ref, computed, watch, onMounted, onBeforeUnmount, nextTick } from 'vue'
import { useRoute } from 'vue-router'
import { ArrowLeft, TopRight, ArrowRight, Refresh, FullScreen } from '@element-plus/icons-vue'
import logoIcon from '@/assets/images/社区管理 (1).png'
import { getDashboardStats } from '@/api/admin'
import CommunityScene from './iot/CommunityScene.vue'
import CarouselPanel from './iot/CarouselPanel.vue'
import MetricChart from './iot/MetricChart.vue'
import { useCommunity, clock, stamp, place, key, colors, query, isBuilding } from './iot/useCommunity'

const route = useRoute()
const scene = ref()
const screenRef = ref()
const { data, devices, category, selected, select, events, history, ready, now, status, refresh } =
  useCommunity()
const refreshing = ref(false)
const isFullscreen = ref(false)
const field = ref('')
const stats = ref({})
const metric = computed(
  () => category.value?.metrics.find((m) => m.key === field.value) || category.value?.metrics[0],
)
watch(category, (c) => {
  if (!c?.metrics.some((m) => m.key === field.value)) field.value = c?.metrics[0]?.key || ''
})

// 设备直达链接只改变当前选中项，总览保留整个社区的数据。
const open = computed(() => events.value.filter((e) => !e.closed_at))
const slices = computed(() =>
  Object.entries(colors)
    .map(([name, color]) => ({
      name,
      value: devices.value.filter((d) => d.state === name).length,
      itemStyle: { color },
    }))
    .filter((item) => item.value),
)
const metrics = computed(() => {
  const valid = devices.value.filter((d) => ['正常', '异常'].includes(d.state)).length
  return [
    ['注册用户', stats.value.totalUsers ?? '—'],
    ['今日订单', stats.value.todayOrders ?? '—'],
    ['有效设备', ready.value ? valid + '/' + devices.value.length : '—'],
    ['待办告警', data.value.events ? open.value.length : '—'],
  ]
})
function pick(d) {
  if (key(d) !== key(selected.value)) select(d)
}
function locate(d) {
  if (!d) return
  scene.value?.focusDevice(d)
}
let routed = false
watch(selected, (d, previous) => {
  if (!previous || !d || key(d) !== key(previous)) return
  if (previous.building !== d.building || previous.floor !== d.floor) scene.value?.focusDevice(d)
})
watch(selected, async (d) => {
  if (!d || routed) return
  routed = true
  await nextTick()
  if (route.query.device) locate(d)
  else if (isBuilding(Number(route.query.building))) scene.value?.pick(Number(route.query.building))
})
let statsTimer
async function loadStats() {
  try {
    stats.value = await getDashboardStats()
  } catch {
    stats.value = {}
  }
}
async function reload() {
  if (refreshing.value) return
  refreshing.value = true
  try {
    await Promise.all([refresh(), loadStats()])
  } finally {
    setTimeout(() => {
      refreshing.value = false
    }, 400)
  }
}
function syncFullscreen() {
  isFullscreen.value = document.fullscreenElement === screenRef.value
}
async function toggleFullscreen() {
  try {
    if (document.fullscreenElement) await document.exitFullscreen()
    else await screenRef.value?.requestFullscreen()
  } catch {
    /* 浏览器拒绝全屏时保持当前状态 */
  }
}
onMounted(() => {
  loadStats()
  statsTimer = setInterval(loadStats, 60000)
  document.addEventListener('fullscreenchange', syncFullscreen)
})
onBeforeUnmount(() => {
  clearInterval(statsTimer)
  document.removeEventListener('fullscreenchange', syncFullscreen)
})
</script>

<style scoped>
.data-screen {
  --bg: #f8f9fa;
  --panel: #fff;
  --raised: #f0f7ff;
  --line: #e8eef4;
  --ink: #2c3e50;
  --secondary: #52677d;
  --muted: #63758a;
  --accent: #2d597b;
  --alert: #bc3c34;
  --edge: 20px;
  --pad: 16px;
  --gap: 16px;
  --feedback: 160ms cubic-bezier(0.22, 1, 0.36, 1);
  color-scheme: light;
  background: var(--bg);
  color: var(--ink);
  font:
    14px/1.6 'Microsoft YaHei UI',
    'PingFang SC',
    'Noto Sans SC',
    sans-serif;
  font-variant-numeric: tabular-nums;
  line-break: strict;
  display: flex;
  flex-direction: column;
  height: 100vh;
  height: 100dvh;
  min-height: 672px;
  gap: var(--gap);
  padding: 0 var(--edge) var(--gap);
}
h1,
h2,
b,
strong {
  font-weight: 600;
}
h1,
h2 {
  text-wrap: balance;
  line-height: 24px;
}
h1 {
  font-size: 20px;
}
h2 {
  font-size: 16px;
}
button,
select,
a {
  background: none;
  border: 0;
  color: inherit;
  font: inherit;
  font-variant-numeric: inherit;
  text-decoration: none;
  border-radius: 8px;
  cursor: pointer;
  transition:
    background-color var(--feedback),
    color var(--feedback);
}
.data-screen :deep(:is(button, select, a):focus-visible) {
  outline: 2px solid var(--accent);
  outline-offset: -2px;
}
a,
.state,
.actions,
.heading,
.sub,
.values {
  display: flex;
  align-items: center;
  gap: 8px;
}
a {
  width: fit-content;
  gap: 4px;
  min-height: 24px;
  color: var(--secondary);
  white-space: nowrap;
  font-size: 13px;
}
svg {
  width: 16px;
  height: 16px;
}
a:hover {
  color: var(--accent);
}
.screen-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 16px;
  min-height: 64px;
  margin-inline: calc(-1 * var(--edge));
  padding-inline: var(--edge);
  background: #0d347c;
  color: white;
}
.screen-header .brand {
  gap: 8px;
  font-size: 20px;
  font-weight: 600;
  color: white;
}
.page-heading {
  display: grid;
  grid-template-columns: 1fr auto 1fr;
  align-items: center;
  min-height: 52px;
  padding: 2px 0 0;
  text-align: center;
}
.back-btn {
  display: inline-flex;
  gap: 6px;
  padding: 8px 16px 8px 0;
  color: #606266;
  font-size: 15px;
  transition: color 0.3s;
}
.back-btn:hover {
  color: #2d597b;
}
.page-heading .actions time {
  font: 15px Consolas, monospace;
  color: var(--muted);
  padding-right: 18px;
  border-right: 1px solid var(--line);
}
.heading-actions .icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  padding: 0;
  border-radius: 8px;
  color: var(--accent);
  transition:
    background-color var(--feedback),
    color var(--feedback);
}
.heading-actions .icon-btn:hover:not(:disabled) {
  background: var(--raised);
  color: #0d347c;
}
.heading-actions .icon-btn:disabled {
  cursor: default;
  opacity: 0.7;
}
.heading-actions .icon-btn:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: -2px;
}
.heading-actions .spinning {
  animation: screen-spin 0.8s linear infinite;
}
@keyframes screen-spin {
  to {
    transform: rotate(360deg);
  }
}
.data-screen:fullscreen {
  background: var(--bg);
}
.data-screen:fullscreen .screen-header {
  display: none;
}
.data-screen:fullscreen .page-heading {
  padding-top: 12px;
}
.title-text {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 2px;
}
.title-text h1 {
  font-size: 34px;
  font-weight: 700;
  line-height: 1.12;
  letter-spacing: 8px;
  padding-left: 8px;
  background: linear-gradient(100deg, #0d347c, #2d597b 55%, #3f7fb5);
  -webkit-background-clip: text;
  background-clip: text;
  color: transparent;
}
.title-text p {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-top: 2px;
  padding-left: 4px;
  font-size: 12px;
  letter-spacing: 4px;
  color: var(--muted);
}
.title-text p::before,
.title-text p::after {
  content: '';
  width: 46px;
  height: 1px;
}
.title-text p::before {
  background: linear-gradient(90deg, transparent, #a8bfd3);
}
.title-text p::after {
  background: linear-gradient(90deg, #a8bfd3, transparent);
}
.actions {
  justify-content: end;
  gap: 20px;
}
.actions button {
  color: rgb(255 255 255 / 90%);
  font-size: 14px;
  white-space: nowrap;
  min-height: 36px;
}
.actions button:hover {
  background: transparent;
  color: white;
  text-decoration: underline;
  text-underline-offset: 6px;
}
.screen-header :is(a, button):focus-visible {
  outline: 2px solid white;
}
.actions time {
  font:
    16px Consolas,
    monospace;
  color: rgb(255 255 255 / 85%);
  padding-right: 20px;
  border-right: 1px solid rgb(255 255 255 / 25%);
}
button:hover,
select:hover {
  color: var(--ink);
  background: var(--raised);
}
button[aria-pressed='true'] {
  color: var(--accent);
  background: var(--raised);
  box-shadow: inset 0 0 0 1px var(--line);
}
.screen-body,
.column-side,
.center-column {
  display: grid;
  gap: var(--gap);
  min-height: 0;
}
.screen-body {
  flex: 1;
  grid-template-columns: minmax(268px, 23%) minmax(0, 1fr) minmax(288px, 24%);
  grid-template-rows: minmax(0, 1fr);
}
.center-column {
  grid-template-rows: minmax(0, 1fr) auto;
}
.column-side {
  grid-template-rows: minmax(204px, 1fr) minmax(0, 1fr) minmax(0, 1.16fr);
  grid-template-columns: minmax(0, 1fr);
}
.right-panels {
  grid-template-rows: minmax(0, 3fr) minmax(0, 4fr);
}
.alerts {
  --row-height: 64px;
}
.points {
  --row-height: 48px;
}
.right-panels .row {
  min-height: 0;
}
.panel,
.map-panel {
  background: var(--panel);
  border: 1px solid var(--line);
  border-radius: 16px;
  box-shadow: 0 4px 20px rgb(40 60 80 / 4%);
}
.panel,
.map-panel {
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.panel {
  padding: var(--pad);
  gap: 12px;
}
.heading {
  color: var(--muted);
  font-size: 13px;
}
.heading h2 {
  color: var(--ink);
}
.heading a,
select {
  margin-left: auto;
}
.truncate {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.grow,
.map-space,
.metrics-grid {
  flex: 1;
  min-height: 0;
}
.metrics-grid {
  overflow: auto;
  scrollbar-width: thin;
  scrollbar-color: #cbd8e3 transparent;
}
.empty {
  display: grid;
  place-items: center;
  height: 100%;
  color: var(--muted);
  font-size: 13px;
}
.metrics-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
}
.metrics-grid div {
  align-content: center;
  padding-block: 4px;
}
.metrics-grid div:nth-child(even) {
  padding-left: var(--pad);
  border-left: 1px solid var(--line);
}
.metrics-grid div:nth-child(n + 3) {
  border-top: 1px solid var(--line);
}
dt,
.sub,
.row small {
  color: var(--muted);
  font-size: 13px;
}
dd {
  font:
    500 28px/1.2 'Segoe UI',
    sans-serif;
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
}
select {
  max-width: 56%;
  height: 32px;
  padding: 0 8px;
  color: var(--secondary);
  background: var(--raised);
  border: 1px solid transparent;
}
.map-space {
  position: relative;
}
.focus-panel .heading {
  min-height: 24px;
}
.focus-panel .sub {
  margin: 0;
}
.focus-panel .empty {
  height: 80px;
}
.sub {
  margin: 0;
  gap: 16px;
  white-space: nowrap;
}
.values button {
  flex: 1;
  min-width: 0;
  color: var(--secondary);
  font-size: 13px;
  padding: 8px;
  text-align: left;
  overflow-wrap: anywhere;
}
.values span,
.row small {
  display: block;
}
.values strong {
  font:
    500 24px/1.2 'Segoe UI',
    sans-serif;
  font-variant-numeric: tabular-nums;
  color: var(--ink);
}
.values [aria-pressed='true'] strong {
  color: var(--accent);
}
.state {
  font-size: 13px;
  color: var(--secondary);
  white-space: nowrap;
}
.state::before {
  content: '';
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--signal, currentColor);
}
.row {
  width: 100%;
  min-height: 48px;
  display: grid;
  align-items: center;
  gap: 8px;
  text-align: left;
  padding: 4px 8px;
  font-size: 13px;
}
.row + .row {
  border-top: 1px solid var(--line);
  border-radius: 0;
}
.row:hover,
.row[aria-pressed='true'] {
  border-radius: 8px;
}
.device {
  grid-template-columns: minmax(0, 1fr) 1.2fr 56px;
}
.device span:nth-child(2) {
  color: var(--secondary);
}
.alert {
  grid-template-columns: minmax(0, 1fr) auto;
}
.alert b {
  font-size: 14px;
}
.alert span:last-child {
  display: flex;
  align-items: center;
  gap: 4px;
  color: var(--secondary);
}
.row small {
  margin-top: 4px;
  font-size: 12px;
}
.hot {
  color: var(--alert);
}
.ok {
  color: var(--accent);
}
@media (min-width: 1680px) and (min-height: 960px) {
  .alerts {
    --row-height: 72px;
  }
  .points {
    --row-height: 52px;
  }
  .data-screen {
    --pad: 20px;
    --edge: 24px;
  }
  .row,
  dt,
  .state,
  .sub,
  .values button,
  .heading,
  a {
    font-size: 15px;
  }
  .row {
    min-height: 52px;
  }
  .device {
    grid-template-columns: minmax(0, 1fr) 1.2fr 64px;
  }
  .row small {
    font-size: 14px;
  }
  dd {
    font-size: 32px;
  }
  h2 {
    font-size: 18px;
  }
}
@media (max-width: 1280px), (max-height: 800px) {
  .alerts {
    --row-height: 60px;
  }
  .points {
    --row-height: 44px;
  }
  .data-screen {
    --pad: 12px;
    --gap: 12px;
    --edge: 12px;
  }
  .screen-header {
    min-height: 56px;
  }
  .actions {
    gap: 12px;
  }
  .actions time {
    padding-right: 12px;
  }
  .panel {
    gap: 8px;
  }
  .column-side:not(.right-panels) {
    grid-template-rows: minmax(180px, 1fr) minmax(0, 1fr) minmax(0, 1.16fr);
  }
  .row {
    min-height: 44px;
    padding-inline: 4px;
  }
  dd {
    font-size: 24px;
  }
  .values strong {
    font-size: 20px;
  }
}
@media (max-width: 1080px) {
  .data-screen {
    height: auto;
    min-height: 100vh;
  }
  .screen-body {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    grid-template-rows: auto auto;
  }
  .center-column {
    grid-area: 1 / 1 / 2 / -1;
    grid-template-rows: auto auto;
  }
  .map-space {
    flex: none;
    height: clamp(360px, 64vw, 560px);
  }
  .column-side:not(.right-panels) {
    grid-template-rows: 208px 224px 244px;
  }
  .row {
    min-height: 40px;
  }
}
@media (max-width: 720px) {
  .page-heading {
    grid-template-columns: 1fr auto;
    row-gap: 4px;
  }
  .title-text {
    grid-area: 1 / 1 / 2 / -1;
  }
  .back-btn {
    padding-right: 0;
  }
}
@media (max-width: 660px) {
  .screen-body {
    display: flex;
    flex-direction: column;
  }
  .screen-header {
    display: flex;
    justify-content: space-between;
    gap: 8px;
  }
  .screen-header .brand {
    font-size: 0;
    gap: 0;
  }
  .page-heading {
    min-height: 44px;
    padding-bottom: 4px;
  }
  .page-heading .actions time {
    padding-right: 12px;
  }
  .title-text h1 {
    font-size: 26px;
    letter-spacing: 4px;
    padding-left: 4px;
  }
  .title-text p {
    display: none;
  }
  .actions {
    gap: 12px;
  }
  .actions button {
    font-size: 13px;
  }
  .center-column {
    order: -1;
  }
  .map-space {
    height: clamp(348px, 96vw, 448px);
  }
  .heading,
  .sub {
    font-size: 12px;
  }
  .sub {
    gap: 8px;
    flex-wrap: wrap;
  }
  .values {
    flex-wrap: wrap;
  }
  .values button {
    flex: 1 0 40%;
  }
  .right-panels {
    height: 572px;
  }
}
</style>
