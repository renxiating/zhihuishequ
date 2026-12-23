<template>
  <div ref="plot" class="plot"></div>
</template>
<script setup>
import { ref, onMounted, onBeforeUnmount, watch } from 'vue'
import * as echarts from 'echarts/core'
import { LineChart, PieChart } from 'echarts/charts'
import { TooltipComponent, GridComponent, LegendComponent, TitleComponent } from 'echarts/components'
import { CanvasRenderer } from 'echarts/renderers'
import dayjs from 'dayjs'
echarts.use([
  LineChart,
  PieChart,
  TooltipComponent,
  GridComponent,
  LegendComponent,
  TitleComponent,
  CanvasRenderer,
])
const props = defineProps({ rows: Array, metric: Object, slices: Array, compact: Boolean })
const plot = ref()
let chart, observer
function draw() {
  if (!chart) return
  const color = '#2d597b'
  const text = '#52677d'
  const common = {
    animation: false,
    textStyle: { color, fontFamily: getComputedStyle(plot.value).fontFamily },
    tooltip: { confine: true, trigger: 'item' },
  }
  if (props.slices) {
    const total = props.slices.reduce((sum, slice) => sum + slice.value, 0)
    const radius = Math.floor(Math.min(chart.getHeight() * 0.45, chart.getWidth() * 0.25))
    const center = Math.round(chart.getWidth() * 0.27)
    const compact = chart.getHeight() < 144
    chart.setOption(
      {
        ...common,
        title: {
          text: String(total),
          subtext: radius >= 60 ? '合计' : '',
          left: center,
          top: 'middle',
          padding: 0,
          itemGap: 4,
          textAlign: 'center',
          textStyle: {
            color: '#2c3e50',
            fontSize: Math.min(24, Math.floor((radius * 1.8) / String(total).length)),
            fontWeight: 500,
          },
          subtextStyle: { color: text, fontSize: 12 },
        },
        legend: {
          right: '3%',
          orient: 'vertical',
          top: 'middle',
          icon: 'circle',
          itemGap: compact ? 8 : 12,
          itemWidth: 8,
          itemHeight: 8,
          textStyle: {
            color: text,
            fontSize: 13,
            rich: {
              label: { width: 44, color: text },
              value: { width: 40, align: 'right', color: '#2c3e50', fontFamily: 'Consolas, monospace' },
            },
          },
          formatter: (name) =>
            '{label|' + name + '}{value|' + props.slices.find((s) => s.name === name)?.value + '}',
        },
        series: [
          {
            type: 'pie',
            center: [center, '50%'],
            radius: [Math.round(radius * 0.76), radius],
            padAngle: props.slices.length > 1 ? 2 : 0,
            itemStyle: { borderRadius: 2 },
            label: { show: false },
            data: props.slices,
          },
        ],
      },
      true,
    )
    return
  }
  const m = props.metric
  if (!m || !props.rows?.length) {
    chart.clear()
    return
  }
  const points = []
  for (const r of [...props.rows].reverse()) {
    const t = Date.parse(r.measured_at)
    if (points.length && t - points.at(-1)[0] > 600000) points.push([t - 300000, null])
    points.push([t, r.values[m.key]])
  }
  const span = points.at(-1)[0] - points[0][0]
  chart.setOption(
    {
      ...common,
      color: [color],
      grid: { left: 7, right: 12, top: 16, bottom: 6, containLabel: true },
      tooltip: {
        trigger: 'axis',
        confine: true,
        valueFormatter: (v) => (v == null ? '缺报' : v + ' ' + m.unit),
      },
      xAxis: {
        type: 'time',
        splitNumber: props.compact ? 3 : 5,
        ...(span === 0 ? { min: points[0][0] - 300000, max: points[0][0] + 300000 } : {}),
        axisLabel: {
          color: text,
          hideOverlap: true,
          formatter: (t) => dayjs(t).format(span > 0 && span < 180000 ? 'HH:mm:ss' : 'HH:mm'),
        },
      },
      yAxis: {
        type: 'value',
        scale: true,
        minInterval: m.integer ? 1 : undefined,
        axisLabel: { color: text },
        splitLine: { lineStyle: { color: '#e5eaf2' } },
      },
      series: [
        {
          type: 'line',
          name: m.label,
          connectNulls: false,
          showSymbol: points.length <= 24,
          symbolSize: 6,
          data: points,
          areaStyle: { opacity: props.compact ? 0.08 : 0.12 },
        },
      ],
    },
    true,
  )
}
watch(() => [props.rows, props.metric, props.slices], draw, { flush: 'post' })
onMounted(() => {
  observer = new ResizeObserver(() => {
    if (!plot.value?.clientWidth || !plot.value?.clientHeight) return
    if (!chart) {
      chart = echarts.init(plot.value)
      draw()
    } else {
      chart.resize()
      if (props.slices) draw()
    }
  })
  observer.observe(plot.value)
})
onBeforeUnmount(() => {
  observer.disconnect()
  chart?.dispose()
})
</script>
<style scoped>
.plot {
  width: 100%;
  height: 100%;
  min-height: 0;
  overflow: hidden;
}
</style>
