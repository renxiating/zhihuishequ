<template>
  <article class="device-card">
    <header>
      <h2 :title="node.name">{{ node.name }}</h2>
      <span v-if="node.name !== node.device" class="id">{{ node.device }}</span>
      <span class="state" :style="{ '--signal': node.color }">{{ node.state }}</span>
    </header>
    <div v-if="rows.length" class="content">
      <table>
        <thead>
          <tr>
            <th>时间</th>
            <th v-for="m in metrics" :key="m.key">{{ m.label }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="r in rows.slice(0, 6)" :key="r.id" :title="stamp(r.measured_at) + ' ' + r.alarm">
            <td>{{ clock(r.measured_at).slice(0, 5) }}</td>
            <td v-for="m in metrics" :key="m.key">{{ r.values[m.key] }}</td>
          </tr>
        </tbody>
        <tfoot>
          <tr :title="'近 ' + hours + ' 小时内 ' + rows.length + ' 条读数的均值'">
            <th>时段均值</th>
            <td v-for="m in metrics" :key="m.key">{{ average(m.key) }}</td>
          </tr>
        </tfoot>
      </table>
      <div class="trend" ref="plot" role="img" :aria-label="node.name + '近' + hours + '小时趋势'"></div>
    </div>
    <div v-else class="empty">近 {{ hours }} 小时暂无读数</div>
  </article>
</template>
<script setup>
import { ref, watch, onBeforeUnmount } from 'vue'
import dayjs from 'dayjs'
import * as echarts from 'echarts/core'
import { LineChart } from 'echarts/charts'
import { TooltipComponent, GridComponent, LegendComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import { stamp, clock } from './useCommunity'
echarts.use([LineChart, TooltipComponent, GridComponent, LegendComponent, CanvasRenderer])
const props = defineProps({ node: Object, metrics: Array, rows: Array, hours: Number })
const plot = ref()
const average = (k) =>
  Number((props.rows.reduce((sum, r) => sum + r.values[k], 0) / props.rows.length).toFixed(2))
let chart, observer
function draw() {
  if (!chart || !props.rows.length) return
  const rows = [...props.rows].reverse()
  const palette = ['#235d98', '#c37a19']
  const times = rows.map((r) => Date.parse(r.measured_at))
  const points = props.metrics.map((m) => {
    const line = []
    rows.forEach((r, i) => {
      if (i && times[i] - times[i - 1] > 600000) line.push([times[i] - 300000, null])
      line.push([times[i], r.values[m.key]])
    })
    return line
  })
  const single = times[0] === times.at(-1)
  chart.setOption(
    {
      animation: false,
      color: palette,
      legend: {
        top: 0,
        itemWidth: 18,
        itemHeight: 8,
        itemGap: 12,
        textStyle: { color: '#52677d', fontSize: 12 },
      },
      tooltip: { trigger: 'axis', confine: true, renderMode: 'richText' },
      grid: { left: 4, right: 4, top: 40, bottom: 4, containLabel: true },
      xAxis: {
        type: 'time',
        splitNumber: 3,
        ...(single ? { min: times[0] - 300000, max: times[0] + 300000 } : {}),
        axisLine: { lineStyle: { color: '#d4dfeb' } },
        axisTick: { show: false },
        axisLabel: { color: '#66798b', hideOverlap: true, formatter: (t) => dayjs(t).format('HH:mm') },
      },
      yAxis: props.metrics.map((m, i) => ({
        type: 'value',
        scale: true,
        splitNumber: 4,
        axisLabel: { color: palette[i], hideOverlap: true },
        splitLine: { show: i === 0, lineStyle: { color: '#e8eef4' } },
      })),
      series: props.metrics.map((m, i) => ({
        type: 'line',
        name: m.label + ' (' + m.unit + ')',
        yAxisIndex: i,
        data: points[i],
        showSymbol: true,
        symbol: 'circle',
        symbolSize: (_, p) =>
          points[i].length < 10 ||
          points[i][p.dataIndex - 1]?.[1] == null ||
          points[i][p.dataIndex + 1]?.[1] == null
            ? 4
            : 0,
        lineStyle: { width: 2 },
      })),
    },
    true,
  )
}
function dispose() {
  observer?.disconnect()
  chart?.dispose()
  chart = null
}
watch(
  plot,
  (el) => {
    dispose()
    if (!el) return
    observer = new ResizeObserver(() => {
      if (!el.clientWidth || !el.clientHeight) return
      if (!chart) {
        chart = echarts.init(el)
        draw()
      } else chart.resize()
    })
    observer.observe(el)
  },
  { flush: 'post' },
)
watch(() => [props.rows, props.metrics], draw, { flush: 'post' })
onBeforeUnmount(dispose)
</script>
<style scoped>
.device-card {
  padding: 16px;
  min-width: 0;
  container-type: inline-size;
}
header,
.state,
button {
  display: flex;
  align-items: center;
  gap: 8px;
}
header {
  margin-bottom: 12px;
}
h2 {
  font-size: 16px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  font-weight: 600;
}
.id,
.state {
  font-size: 13px;
  color: #63758a;
  white-space: nowrap;
}
.state::before {
  content: '';
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--signal);
}
button {
  margin-left: auto;
  background: none;
  border: none;
  color: #2d597b;
  cursor: pointer;
  gap: 4px;
  white-space: nowrap;
  font-size: 13px;
  padding: 4px;
}
button:hover {
  text-decoration: underline;
}
svg {
  width: 14px;
  height: 14px;
}
.content {
  display: grid;
  grid-template-columns: minmax(0, 0.92fr) minmax(0, 1.08fr);
  gap: 12px;
  align-items: start;
}
table {
  width: 100%;
  border-collapse: collapse;
  font-size: 13px;
  font-variant-numeric: tabular-nums;
}
th,
td {
  height: 28px;
  padding: 0 8px;
  text-align: center;
  border: 1px solid #e6edf4;
}
th,
tfoot {
  font-weight: 500;
  background: #f4f8fc;
  color: #2d597b;
}
.trend {
  height: 224px;
  min-width: 0;
}
.empty {
  height: 224px;
  display: grid;
  place-items: center;
  color: #63758a;
}
@container (max-width: 540px) {
  .content {
    grid-template-columns: minmax(0, 1fr);
  }
  .trend {
    height: 192px;
  }
}
@container (max-width: 380px) {
  header {
    flex-wrap: wrap;
  }
  h2 {
    max-width: 100%;
    font-size: 14px;
  }
  .id,
  .state {
    font-size: 12px;
  }
  th,
  td {
    padding-inline: 4px;
    font-size: 12px;
  }
}
</style>
