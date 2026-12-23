import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { useRoute } from 'vue-router'
import dayjs from 'dayjs'
import request from '@/utils/request'

const deviceKinds = ['environment', 'meter']
export const buildingCount = 9
export const isBuilding = (id) => Number.isInteger(id) && id >= 1 && id <= buildingCount
export const clock = (t) => (t ? dayjs(t).format('HH:mm:ss') : '—')
export const stamp = (t) => (t ? dayjs(t).format('MM-DD HH:mm:ss') : '—')
export const key = (d) => d && d.kind + '/' + d.device
export const place = (d) => (d?.building > 0 ? d.building + ' 号楼 · ' + d.floor + ' 层' : '待定位')
export const query = (d) => (d ? { kind: d.kind, device: d.device } : {})
export const simulator = (d) =>
  'http://127.0.0.1:9086/?' + new URLSearchParams({ ...query(d), origin: location.origin })
export const local = ['localhost', '127.0.0.1', '[::1]'].includes(location.hostname)
export const colors = {
  正常: '#30669a',
  异常: '#d04a43',
  延迟: '#d38b1b',
  超时: '#9daebf',
  待上报: '#788da2',
  未知: '#9daebf',
}
export const statusText = (row, ready, now) => {
  if (!ready) return '未知'
  if (!row) return '待上报'
  const age = now - Date.parse(row.measured_at)
  if (age > 900000) return '超时'
  if (age > 420000) return '延迟'
  return row.alarm ? '异常' : '正常'
}
export const readings = (row, category) =>
  row && category
    ? category.metrics.map((m) => m.label + ' ' + row.values[m.key] + m.unit).join(' · ')
    : '暂无采集数据'

export function useCommunity({ groupHistory = false } = {}) {
  const route = useRoute()
  const kind = ref(deviceKinds.includes(route.query.kind) ? route.query.kind : 'environment')
  const device = ref(
    (!route.query.kind || kind.value === route.query.kind) &&
      /^[a-zA-Z0-9_-]{1,48}$/.test(route.query.device || '')
      ? route.query.device
      : '',
  )
  const data = ref({}),
    error = ref(''),
    streaming = ref(false),
    now = ref(Date.now())
  const ready = computed(() => !error.value && data.value.state === '已订阅')
  const categories = computed(() => data.value.categories || [])
  const devices = computed(() => {
    const samples = new Map((data.value.latest || []).map((r) => [key(r), r]))
    return (data.value.devices || []).map((d) => {
      const row = samples.get(key(d))
      const state = statusText(row, ready.value, now.value)
      return {
        ...d,
        row,
        state,
        color: colors[state],
        category: categories.value.find((c) => c.kind === d.kind),
      }
    })
  })
  const selected = computed(() =>
    devices.value.find((d) => d.kind === kind.value && d.device === device.value),
  )
  const events = computed(() =>
    (data.value.events || []).map((e) => ({ ...e, node: devices.value.find((d) => key(d) === key(e)) })),
  )
  const history = computed(() =>
    (data.value.history || []).filter((r) => r.device === device.value && r.kind === kind.value),
  )
  const category = computed(() => categories.value.find((c) => c.kind === kind.value))
  const status = computed(
    () =>
      error.value ||
      (ready.value ? (streaming.value ? '实时推送' : '定时刷新') : data.value.state || '正在连接'),
  )
  let poll,
    reconnect,
    pending,
    debounce,
    ticker,
    stopped = false
  const stream = new AbortController()
  async function refresh() {
    clearTimeout(poll)
    pending?.abort()
    const controller = (pending = new AbortController())
    try {
      const result = await request.get('/admin/iot', {
        params: { kind: kind.value, device: device.value, scope: groupHistory ? 'group' : undefined },
        signal: controller.signal,
      })
      if (controller.signal.aborted) return
      // Older local servers may still include devices that are no longer monitored.
      for (const field of ['categories', 'devices', 'latest', 'recent', 'history', 'events', 'alarms']) {
        result[field] = (result[field] || []).filter((row) => deviceKinds.includes(row.kind))
      }
      for (const d of result.devices) {
        if (!isBuilding(d.building)) d.building = d.floor = 0
      }
      data.value = result
      if (!device.value)
        device.value =
          result.history?.[0]?.device || result.devices?.find((d) => d.kind === kind.value)?.device || ''
      now.value = Date.now()
      error.value = ''
    } catch (e) {
      if (!controller.signal.aborted) error.value = '刷新失败'
    } finally {
      if (!stopped && !controller.signal.aborted)
        poll = setTimeout(refresh, streaming.value && !error.value ? 30000 : 5000)
    }
  }
  function select(d) {
    if (!d) return
    kind.value = d.kind
    device.value = d.device
    refresh()
  }
  function changeMode(k) {
    select(devices.value.find((d) => d.kind === k) || { kind: k, device: '' })
  }
  async function listen() {
    try {
      // Fetch streams carry the same authorization header as the dashboard.
      const res = await fetch('/api/v1/admin/iot/events', {
        headers: { Authorization: 'Bearer ' + localStorage.getItem('token') },
        signal: stream.signal,
      })
      if (!res.ok || !res.headers.get('content-type')?.includes('text/event-stream')) throw Error('SSE')
      const reader = res.body.pipeThrough(new TextDecoderStream()).getReader()
      streaming.value = true
      let buffer = ''
      while (!stopped) {
        const { value, done } = await reader.read()
        if (done) break
        const chunks = (buffer + value).split('\n\n')
        buffer = chunks.pop()
        if (chunks.some((line) => line.startsWith('data:'))) {
          clearTimeout(debounce)
          debounce = setTimeout(refresh, 160)
        }
      }
    } catch {
      /* Use polling until the stream is available again. */
    } finally {
      streaming.value = false
      if (!stopped) {
        refresh()
        reconnect = setTimeout(listen, 4000)
      }
    }
  }
  onMounted(() => {
    refresh()
    listen()
    ticker = setInterval(() => {
      now.value = Date.now()
    }, 1000)
  })
  onBeforeUnmount(() => {
    stopped = true
    stream.abort()
    pending?.abort()
    clearTimeout(poll)
    clearTimeout(debounce)
    clearTimeout(reconnect)
    clearInterval(ticker)
  })
  return {
    kind,
    device,
    data,
    ready,
    category,
    categories,
    devices,
    events,
    selected,
    history,
    status,
    now,
    error,
    select,
    changeMode,
    refresh,
  }
}
