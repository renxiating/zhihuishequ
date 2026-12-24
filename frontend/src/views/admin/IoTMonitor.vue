<template>
  <div class="iot" lang="zh-Hans">
    <Navbar />
    <div class="container custom-container">
      <div class="page-nav">
        <div class="back-btn" @click="$router.push('/admin')">
          <el-icon class="back-icon"><ArrowLeft /></el-icon>
          <span>返回<span class="back-destination">管理后台</span></span>
        </div>
        <h1 class="page-title highlight-title">检测总览</h1>
        <button class="manage-devices" @click="showDevices = true">设备管理</button>
      </div>
      <main aria-label="物联网管理中心">
      <div class="toolbar">
        <div class="switch" role="group" aria-label="设备类别">
          <button
            v-for="c in categories"
            :key="c.kind"
            :aria-pressed="kind === c.kind"
            @click="choose(c.kind)"
          >
            {{ c.label }}
          </button>
        </div>
        <div class="options">
          <select aria-label="筛选设备" v-model="filterDevice">
            <option value="">全部设备</option>
            <option v-for="d in nodes" :key="d.device" :value="d.device">
              {{ d.name === d.device ? d.device : d.device + ' · ' + d.name }}
            </option>
          </select>
          <select v-model.number="hours" aria-label="时间范围">
            <option v-for="h in [1, 6, 24]" :key="h" :value="h">近 {{ h }} 小时</option>
          </select>
          <button class="export" v-if="list" :disabled="!records.length" @click="exportRecords">
            <Download />导出原始记录
          </button>
          <div class="switch view" role="group" aria-label="视图切换">
            <button :aria-pressed="!list" @click="list = false"><Grid />图表</button>
            <button :aria-pressed="list" @click="list = true"><List />列表</button>
          </div>
        </div>
      </div>
      <p v-if="error" class="warn" role="alert">刷新失败，当前显示上次读数</p>
      <p v-else-if="!ready" class="warn" role="status">{{ status }}</p>
      <div v-if="!list" class="charts">
        <DeviceTrend
          v-for="d in shown"
          :key="key(d)"
          :node="d"
          :metrics="category.metrics"
          :hours="hours"
          :rows="byDevice.get(d.device) || []"
        />
        <p class="empty" v-if="!shown.length">暂无设备</p>
      </div>
      <section v-else class="records">
        <div class="scroll" ref="recordsScroll">
          <table>
            <thead>
              <tr>
                <th v-for="title in columns" :key="title">{{ title }}</th>
                <th>操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="r in paged" :key="r.id">
                <td
                  v-for="(value, i) in cells(r)"
                  :key="i"
                  :class="{ warn: r.alarm && i === columns.length - 1 }"
                >
                  {{ value }}
                </td>
                <td>
                  <div class="actions">
                    <button @click="detail(r)">趋势</button><router-link :to="screen(r)">定位</router-link>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
          <div v-if="!records.length" class="empty">暂无采集记录</div>
        </div>
        <el-pagination
          v-model:current-page="page"
          v-model:page-size="pageSize"
          :page-sizes="[10, 20, 50, 100]"
          :total="records.length"
          :pager-count="5"
          layout="total, sizes, prev, pager, next"
          background
        />
      </section>
      <el-dialog v-model="showAlerts" title="告警处理" width="min(620px,94vw)">
        <section class="alerts" id="alerts" tabindex="-1">
          <div class="line">
            <h2>告警</h2>
            <span :class="{ warn: visibleEvents.length && alarmFilter !== '已关闭' }">
              {{ visibleEvents.length }} 条
            </span>
            <select v-model="alarmFilter" aria-label="告警状态" @change="focused = null">
              <option value="pending">全部待办</option>
              <option v-for="s in ['待认领', '处理中', '待复核', '已关闭']" :key="s">{{ s }}</option>
              <option value="">全部告警</option>
            </select>
          </div>
          <div class="events">
            <article v-for="e in visibleEvents" :key="e.id">
              <button
                class="event"
                :aria-expanded="focused === e.id"
                :aria-controls="'event-' + e.id"
                @click="focused = focused === e.id ? null : e.id"
              >
                <span class="event-title">
                  <b :class="{ warn: !e.recovered_at && !e.closed_at }">{{ e.rule }}</b>
                  <span>{{ stage(e) }}</span><ArrowDown />
                </span>
                <span class="event-meta">
                  <span>{{ e.device }}</span><span>{{ place(e.node) }}</span>
                  <time :title="stamp(e.last_at)">{{ clock(e.last_at) }}</time>
                </span>
              </button>
              <div :id="'event-' + e.id" v-show="focused === e.id" class="event-detail">
                <p>首次 {{ stamp(e.started_at) }} · {{ e.hits }} 次</p>
                <p v-if="e.handler">处理人 #{{ e.handler }}</p>
                <p v-if="e.recovered_at">恢复 {{ stamp(e.recovered_at) }}</p>
                <p v-if="e.note">{{ e.note }}</p>
                <div class="actions">
                  <button v-if="e.node" @click="detail(e.node)">趋势</button>
                  <router-link v-if="e.node" :to="screen(e.node)">定位</router-link>
                  <button v-if="!e.handler && !e.closed_at" :disabled="busy" @click="act(e, 'claim')">
                    认领
                  </button>
                  <button
                    v-if="!data.simulated && !e.repair_id && !e.recovered_at && !e.closed_at"
                    :disabled="busy"
                    @click="act(e, 'repair')"
                  >
                    转报修
                  </button>
                  <button v-if="e.recovered_at && !e.closed_at" :disabled="busy" @click="act(e, 'close')">
                    复核关闭
                  </button>
                  <router-link v-if="e.repair_id" to="/admin/repairs">工单 #{{ e.repair_id }}</router-link>
                </div>
              </div>
            </article>
            <div class="empty" v-if="!visibleEvents.length">{{ ready ? '暂无告警' : status }}</div>
          </div>
        </section>
      </el-dialog>
      <el-dialog v-model="showDevices" title="设备管理" width="min(1180px,96vw)"
        ><section class="devices">
          <div class="line">
            <h2>设备列表</h2>
            <span class="muted">{{ filtered.length }} 台</span>
            <input type="search" v-model.trim="filter" placeholder="编号、名称或位置" aria-label="筛选设备" />
            <select v-model="stateFilter" aria-label="设备状态">
              <option value="">全部状态</option>
              <option v-for="s in Object.keys(colors)" :key="s">{{ s }}</option>
            </select>
          </div>
          <div class="scroll">
            <table>
              <thead>
                <tr>
                  <th>序号</th>
                  <th>设备</th>
                  <th>位置</th>
                  <th>状态</th>
                  <th>最近采集</th>
                  <th>读数</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="(d, i) in filtered"
                  :key="key(d)"
                  :class="{ current: d.device === filterDevice && d.kind === kind }"
                >
                  <td class="seq">{{ i + 1 }}</td>
                  <td class="name">
                    {{ d.name }}<small>{{ d.device }}</small>
                  </td>
                  <td>{{ place(d) }}</td>
                  <td>
                    <span
                      class="state"
                      :class="{ warn: d.state === '异常' }"
                      :style="{ '--signal': d.color }"
                      :title="d.row?.alarm"
                      >{{ d.state }}</span
                    >
                  </td>
                  <td>
                    <time>{{ stamp(d.last_sample) }}</time>
                  </td>
                  <td class="wrap">{{ readings(d.row, d.category) }}</td>
                  <td>
                    <div class="actions">
                      <button @click="detail(d)">趋势</button>
                      <router-link :to="screen(d)">定位</router-link>
                      <button @click="edit(d)">编辑</button>
                    </div>
                  </td>
                </tr>
              </tbody>
            </table>
            <p v-if="!filtered.length" class="empty">暂无设备</p>
          </div>
        </section> </el-dialog
      ><el-dialog v-model="editing" title="编辑设备" width="min(440px,92vw)">
        <form class="location" @submit.prevent="save">
          <label
            >设备编号<span>{{ draft.device }}</span></label
          >
          <label>设备名称<input v-model.trim="draft.name" maxlength="64" required /></label>
          <label
            >楼栋<select v-model.number="draft.building">
              <option :value="0">待定位</option>
              <option v-for="n in buildingCount" :key="n" :value="n">{{ n }} 号楼</option>
            </select></label
          >
          <label v-if="draft.building > 0"
            >楼层<select v-model.number="draft.floor">
              <option v-for="n in 5" :key="n" :value="n">{{ n }} 层</option>
            </select></label
          >
          <button :disabled="busy">保存</button>
        </form>
      </el-dialog>
    </main>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Grid, List, Download, ArrowDown, ArrowLeft } from '@element-plus/icons-vue'
import Navbar from '@/components/layout/Navbar.vue'
import request from '@/utils/request'
import DeviceTrend from './iot/DeviceTrend.vue'
import {
  useCommunity,
  buildingCount,
  key,
  stamp,
  clock,
  query,
  place,
  colors,
  readings,
} from './iot/useCommunity'
const route = useRoute()
const {
  data,
  devices,
  events,
  categories,
  category,
  device,
  kind,
  status,
  ready,
  error,
  select,
  refresh,
  changeMode,
} = useCommunity({ groupHistory: true })
const list = ref(false)
const filterDevice = ref(device.value)
const hours = ref(1),
  page = ref(1),
  pageSize = ref(20)
const filter = ref(''),
  stateFilter = ref(''),
  alarmFilter = ref('pending'),
  focused = ref(null)
const draft = ref({}),
  editing = ref(false),
  busy = ref(false)
const showDevices = ref(route.hash === '#devices'),
  showAlerts = ref(false)
const screen = (d) => ({ path: '/data', query: query(d) })
const stage = (e) => (e.closed_at ? '已关闭' : e.recovered_at ? '待复核' : e.handler ? '处理中' : '待认领')
const nodes = computed(() => devices.value.filter((d) => d.kind === kind.value))
const shown = computed(() =>
  nodes.value.filter((d) => !filterDevice.value || filterDevice.value === d.device),
)
const nodeMap = computed(() => new Map(nodes.value.map((d) => [d.device, d])))
const records = computed(() => {
  const since = Date.parse(data.value.now) - hours.value * 3600000
  return (data.value.history || []).filter(
    (r) =>
      r.kind === kind.value &&
      (!filterDevice.value || filterDevice.value === r.device) &&
      Date.parse(r.measured_at) >= since,
  )
})
const byDevice = computed(() => {
  const map = new Map()
  for (const row of records.value) {
    if (!map.has(row.device)) map.set(row.device, [])
    map.get(row.device).push(row)
  }
  return map
})
const recordsScroll = ref()
watch([page, pageSize, hours, kind, filterDevice], () => {
  if (recordsScroll.value) recordsScroll.value.scrollTop = 0
})
const paged = computed(() =>
  records.value.slice((page.value - 1) * pageSize.value, page.value * pageSize.value),
)
watch([hours, kind, filterDevice, pageSize], () => {
  page.value = 1
})
watch(data, () => {
  if (filterDevice.value && !nodeMap.value.has(filterDevice.value)) filterDevice.value = ''
})
const columns = computed(() => [
  '采集时间',
  '设备编号',
  '设备名称',
  '位置',
  ...(category.value?.metrics || []).map((m) => m.label + ' (' + m.unit + ')'),
  '接收时间',
  '判定',
])
function cells(r) {
  const d = nodeMap.value.get(r.device)
  return [
    stamp(r.measured_at),
    r.device,
    d?.name || '—',
    place(d),
    ...category.value.metrics.map((m) => r.values[m.key]),
    stamp(r.received_at),
    r.alarm || '正常',
  ]
}
function exportRecords() {
  const csvCell = (value) => {
    const s = String(value)
    return (
      '"' + (/^[=+@\-\t\r]/.test(s) && typeof value === 'string' ? "'" : '') + s.replaceAll('"', '""') + '"'
    )
  }
  const rows = [
    columns.value,
    ...records.value.map((r) => {
      const fields = cells(r)
      fields[0] = r.measured_at
      fields[fields.length - 2] = r.received_at
      return fields
    }),
  ]
  const csv = rows.map((row) => row.map(csvCell).join(',')).join('\r\n')
  const url = URL.createObjectURL(new Blob(['\ufeff', csv], { type: 'text/csv;charset=utf-8' }))
  const link = document.createElement('a')
  link.href = url
  link.download =
    (data.value.simulated ? '模拟数据-' : '') + category.value.label + '-' + (filterDevice.value || '全部设备') + '-' + hours.value + '小时.csv'
  link.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
function choose(k) {
  filterDevice.value = ''
  if (k !== kind.value) changeMode(k)
}
function detail(d) {
  showDevices.value = showAlerts.value = false
  if (kind.value !== d.kind) select(d)
  list.value = false
  filterDevice.value = d.device
  window.scrollTo(0, 0)
}
if (route.hash === '#alerts' || route.query.tab === 'alerts') {
  watch(
    data,
    () => {
      focused.value = visibleEvents.value[0]?.id ?? null
      showAlerts.value = true
    },
    { once: true },
  )
}
const filtered = computed(() =>
  devices.value.filter(
    (d) =>
      (!stateFilter.value || stateFilter.value === d.state) &&
      (d.name + d.device + place(d))
        .toLowerCase()
        .replaceAll(' ', '')
        .includes(filter.value.toLowerCase().replaceAll(' ', '')),
  ),
)
const visibleEvents = computed(() =>
  events.value.filter((e) =>
    alarmFilter.value === 'pending' ? !e.closed_at : !alarmFilter.value || stage(e) === alarmFilter.value,
  ),
)
function edit(d) {
  draft.value = { kind: d.kind, device: d.device, name: d.name, building: d.building, floor: d.floor || 1 }
  editing.value = true
}
async function submit(body) {
  if (busy.value) return
  busy.value = true
  try {
    await request.post('/admin/iot/action', body)
    editing.value = false
    ElMessage.success('已保存')
    await refresh()
  } catch (e) {
    ElMessage.error(e.message)
  } finally {
    busy.value = false
  }
}
function save() {
  submit({
    action: 'locate',
    node: { ...draft.value, floor: draft.value.building > 0 ? draft.value.floor : 0 },
  })
}
async function act(e, action) {
  let note = ''
  try {
    if (action === 'repair') await ElMessageBox.confirm('确认创建模拟设备巡检工单？', '转报修')
    if (action === 'close')
      note = (
        await ElMessageBox.prompt('请记录设备恢复情况与处理结果', '复核关闭', {
          inputPattern: /\S/,
          inputErrorMessage: '请填写处理结果',
        })
      ).value
  } catch {
    return
  }
  await submit({ id: e.id, action, note })
}
</script>

<style scoped>
.iot {
  --ink: #2c3e50;
  --muted: #63758a;
  --accent: #2d597b;
  --raised: #f0f7ff;
  --line: #e8eef4;
  --alert: #bc3c34;
  --gap: 16px;
  --pad: 20px;
  min-height: 100vh;
  background: #f8f9fa;
  color: var(--ink);
  font:
    14px/1.6 'Microsoft YaHei UI',
    'PingFang SC',
    'Noto Sans SC',
    sans-serif;
  font-variant-numeric: tabular-nums;
  line-break: strict;
}
h1,
h2,
b,
strong {
  font-weight: 600;
}
h2 {
  font-size: 16px;
  white-space: nowrap;
}
button,
input,
select,
a {
  font: inherit;
  font-variant-numeric: inherit;
  color: var(--accent);
  background: transparent;
  border: 0;
  border-radius: 8px;
  text-decoration: none;
  cursor: pointer;
}
button,
a {
  transition:
    background-color 160ms ease-out,
    color 160ms ease-out;
}
button:disabled {
  opacity: 0.6;
  cursor: wait;
}
input,
select {
  max-width: 100%;
  height: 36px;
  padding-inline: 12px;
  font-size: 13px;
  background: var(--raised);
  text-overflow: ellipsis;
}
input {
  cursor: text;
  background: white;
  border: 1px solid #d6e1ed;
}
input::placeholder {
  color: var(--muted);
}
a:hover,
.actions button:hover,
.export:hover {
  text-decoration: underline;
  text-underline-offset: 4px;
}
:is(a, button, input, select):focus-visible {
  outline: 2px solid #30669a;
  outline-offset: -2px;
}
section:focus {
  outline: none;
}
svg {
  width: 16px;
  height: 16px;
  flex: none;
}
.line,
.actions,
.event-title,
.event-meta,
a,
.state {
  display: flex;
  align-items: center;
  gap: 8px;
}
a {
  gap: 4px;
}
.custom-container {
  max-width: 1200px;
  margin: 0 auto;
  padding: 0 16px;
}
.page-nav {
  display: grid;
  grid-template-columns: 1fr auto 1fr;
  align-items: center;
  gap: 16px;
  padding: 24px 0 20px;
}
.back-btn {
  display: inline-flex;
  align-items: center;
  justify-self: start;
  color: #606266;
  font-size: 15px;
  cursor: pointer;
  transition: color 0.3s;
  padding: 8px 16px 8px 0;
}
.back-btn:hover {
  color: #2d597b;
}
.manage-devices {
  justify-self: end;
  white-space: nowrap;
  min-height: 36px;
}
.manage-devices:hover {
  text-decoration: underline;
}
.back-icon {
  margin-right: 6px;
  font-size: 16px;
}
.page-title {
  display: inline-block;
  justify-self: center;
  position: relative;
  font-size: 32px;
  color: #2c3e50;
  font-weight: 700;
  margin: 0;
  line-height: 1.2;
  white-space: nowrap;
  z-index: 1;
}
.page-title::after {
  content: '';
  position: absolute;
  bottom: 4px;
  left: -5%;
  width: 110%;
  height: 14px;
  background-color: #2d597b;
  opacity: 0.15;
  border-radius: 6px;
  z-index: -1;
  transition: all 0.3s ease;
}
main {
  padding: 0 0 24px;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  gap: var(--gap);
}
.toolbar,
.options,
.switch,
.export {
  display: flex;
  align-items: center;
  gap: 12px;
}
.toolbar,
.device-card,
.records {
  background: #fff;
  border: 1px solid var(--line);
  border-radius: 14px;
  box-shadow: 0 4px 20px rgb(40 60 80 / 4%);
}
.toolbar {
  padding: 12px 16px;
  flex-wrap: wrap;
}
.options {
  margin-left: auto;
  flex-wrap: wrap;
  gap: 8px;
}
.options select:first-child {
  width: 150px;
}
.switch {
  gap: 4px;
  background: #f2f5f9;
  padding: 4px;
  border-radius: 10px;
}
.switch button,
.export {
  min-height: 32px;
  display: flex;
  align-items: center;
  padding: 0 12px;
  gap: 6px;
  white-space: nowrap;
}
.switch button[aria-pressed='true'] {
  background: #2d597b;
  color: #fff;
}
.switch button[aria-pressed='false']:hover,
.event:hover,
tr:hover,
.export:hover,
tr.current {
  background: var(--raised);
}
.export {
  border: 1px solid #d6e1ed;
  min-height: 36px;
}
.charts {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: var(--gap);
}
.charts:has(> :only-child) {
  grid-template-columns: minmax(0, 1fr);
}
.records {
  overflow: hidden;
}
.records .scroll {
  margin: 0;
  max-height: calc(100dvh - 282px);
  min-height: 240px;
}
.records th {
  background: #eef5fc;
  color: var(--accent);
}
.records td,
.records th {
  padding: 10px 16px;
}
.records .actions {
  justify-content: center;
}
.records :deep(.el-pagination) {
  justify-content: center;
  padding: 16px;
  flex-wrap: wrap;
  gap: 8px;
  --el-color-primary: #2d597b;
}
.events {
  max-height: 56vh;
}
.line {
  flex-wrap: wrap;
}
.devices input,
.alerts select {
  margin-left: auto;
}
.actions button,
.actions a {
  min-height: 32px;
}
.warn {
  color: var(--alert);
}
.muted,
small,
.event-meta,
.event-detail {
  color: var(--muted);
  font-size: 13px;
}
.state {
  white-space: nowrap;
}
.state::before {
  content: '';
  border-radius: 50%;
  width: 8px;
  height: 8px;
  background: var(--signal);
}
.alerts {
  display: flex;
  flex-direction: column;
}
.events,
.scroll {
  overflow: auto;
  scrollbar-width: thin;
  scrollbar-color: #cbd8e3 transparent;
}
.events {
  margin-top: 12px;

  min-height: 0;
}
article + article {
  border-top: 1px solid var(--line);
}
.event {
  width: 100%;
  color: var(--ink);
  padding: 12px 8px;
  text-align: left;
}
.event-title span {
  margin-left: auto;
  color: var(--accent);
  font-size: 13px;
  white-space: nowrap;
}
.event[aria-expanded='true'] svg {
  transform: rotate(180deg);
}
.event-meta {
  margin-top: 4px;
  gap: 12px;
  flex-wrap: wrap;
  overflow-wrap: anywhere;
}
.event-meta time {
  margin-left: auto;
}
.event-detail {
  padding: 0 8px 8px;
  overflow-wrap: anywhere;
}
.actions {
  gap: 16px;
  font-size: 13px;
  flex-wrap: wrap;
}
.empty {
  display: grid;
  place-items: center;
  height: 100%;
  min-height: 80px;
  color: var(--muted);
}
.scroll {
  margin-top: 12px;
  max-height: 56vh;
}
table {
  width: 100%;
  border-collapse: collapse;
  text-align: center;
  white-space: nowrap;
}
th,
td {
  padding: 12px;
  border-bottom: 1px solid var(--line);
}
th {
  font-weight: 500;
  color: #52677d;
  background: #f8f9fa;
  position: sticky;
  top: 0;
}
td small {
  display: block;
}
.devices th:first-child,
.devices td:first-child {
  width: 64px;
  color: var(--muted);
}
.devices .actions {
  justify-content: center;
}
td .actions {
  flex-wrap: nowrap;
}
.name,
.wrap {
  min-width: 136px;
  max-width: 300px;
  white-space: normal;
  overflow-wrap: anywhere;
}
.name {
  max-width: 192px;
}
time {
  font-variant-numeric: tabular-nums;
}
.location {
  display: grid;
  gap: 16px;
}
.location label {
  display: grid;
  grid-template-columns: 108px minmax(0, 1fr);
  align-items: center;
  overflow-wrap: anywhere;
}
.location button {
  background: var(--accent);
  color: white;
  height: 40px;
}
@media (max-width: 1260px) {
  main {
    padding: 0 0 24px;
    --gap: 12px;
  }
  .custom-container {
    padding: 0 12px;
  }
  .options select:first-child {
    width: 120px;
  }
  .toolbar {
    gap: 8px;
    padding: 8px;
  }
}
@media (max-width: 1160px) {
  .charts {
    grid-template-columns: minmax(0, 1fr);
  }
  .toolbar:has(.export) .options {
    width: 100%;
  }
  .options .view {
    margin-left: auto;
  }
}
@media (max-width: 960px) {
  .options {
    width: 100%;
  }
  .records .scroll {
    max-height: 62vh;
  }
  .page-nav {
    padding-top: 16px;
  }
}
@media (max-width: 660px) {
  .back-destination {
    display: none;
  }
  .page-nav {
    padding: 16px 0 12px;
    gap: 8px;
  }
  .page-title {
    font-size: 26px;
  }
  .toolbar {
    position: relative;
  }
  .switch.view {
    position: absolute;
    right: 8px;
    top: 8px;
  }
  .switch button {
    font-size: 13px;
    padding-inline: 8px;
  }
  .options select,
  .options select:first-child {
    flex: 1;
    min-width: 0;
    padding-inline: 4px;
    width: auto;
  }
  .export {
    padding: 0 8px;
    font-size: 12px;
  }
  .records :deep(.el-pagination) {
    padding: 12px 4px;
    gap: 4px;
  }
  .records :deep(.el-pagination)::before {
    content: '';
    order: 1;
    flex-basis: 100%;
  }
  .records :deep(.el-pagination > :is(.btn-prev, .el-pager, .btn-next)) {
    order: 2;
    margin: 0;
  }
  .devices input {
    order: 1;
    width: 100%;
  }
  .devices select {
    margin-left: auto;
  }
  .devices .scroll {
    max-height: 65vh;
  }
  .devices th:first-child,
  .devices td:first-child {
    display: none;
  }
  .devices table,
  .devices tbody {
    display: block;
  }
  .devices thead {
    display: none;
  }
  .devices tr {
    display: grid;
    grid-template-columns: 1fr auto;
    align-items: center;
    padding: 12px 8px;
    border-top: 1px solid var(--line);
    font-size: 13px;
  }
  .devices td {
    border: 0;
    padding: 0;
    max-width: none;
    min-width: 0;
  }
  .devices td:nth-child(4) {
    grid-area: 1 / 2;
    justify-self: end;
  }
  .devices td:nth-child(3),
  .devices td:nth-child(5) {
    font-size: 12px;
    color: var(--muted);
  }
  .devices td:nth-child(5) {
    justify-self: end;
  }
  .devices td:nth-child(n + 6) {
    grid-column: 1 / -1;
    margin-top: 4px;
  }
  td small {
    display: inline;
    margin-left: 8px;
  }
  .devices .actions {
    justify-content: space-between;
  }
}
@media (max-width: 360px) {
  .switch.view svg,
  .export svg {
    display: none;
  }
  .switch button {
    padding-inline: 6px;
  }
  .records :deep(.el-pager li) {
    margin-inline: 2px;
  }
}
</style>
