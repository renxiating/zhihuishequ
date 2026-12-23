<template>
  <div class="scene">
    <div class="toolbar">
      <h2 v-if="building">{{ building }} 号楼</h2>
      <div class="tools">
        <button v-if="building" @click="reset"><Back />返回</button>
        <button @click="pins = !pins">
          <component :is="pins ? Hide : View" />{{ pins ? '隐藏点位' : '显示点位' }}
        </button>
        <button v-if="!building" @click="reset"><RefreshLeft />复位</button>
      </div>
    </div>
    <div class="viewport" ref="host">
      <div
        class="surface"
        ref="surface"
        @pointerdown="begin"
        @click="hit($event, true)"
        @pointermove="hit($event, false)"
        @pointerleave="hover = null"
      ></div>
      <div v-if="failed" class="fallback">
        <strong>选择楼栋或楼层</strong>
        <button v-for="n in building ? 5 : buildingCount" :key="n" @click="pick(n)">
          {{ n }}{{ building ? '层' : '号楼' }}
        </button>
      </div>
      <div v-else-if="!loaded" class="loader">加载中…</div>
      <div v-show="loaded && pins" class="labels" ref="labels">
        <button
          v-for="pin in visible"
          :key="pin.id"
          class="pin"
          :class="{ block: !building, chosen: pin.chosen }"
          :style="{ '--signal': pin.color }"
          :aria-label="pin.title"
          :title="pin.title"
          @click="pin.device ? focusDevice(pin.device) : pick(pin.anchor)"
        >
          <i></i><span>{{ pin.text }}</span>
        </button>
      </div>
      <div v-if="hover" class="tip" :style="{ left: hover.x + 'px', top: hover.y + 'px' }">
        <b>{{ building ? building + ' 号楼 · ' + hover.id + ' 层' : hover.id + ' 号楼' }}</b>
        <div v-for="d in at(hover.id)" :key="key(d)">{{ d.name }} · {{ summary(d) }} · {{ d.state }}</div>
        <div v-if="!at(hover.id).length">暂无设备</div>
      </div>
    </div>
    <div class="legend">
      <span
        v-for="state in ['正常', '异常', '延迟', '超时或未知']"
        :key="state"
        :style="{ '--signal': colors[state] || colors.未知 }"
        >{{ state }}</span
      >
    </div>
  </div>
</template>

<script setup>
import { ref, computed, onMounted, onBeforeUnmount, watch } from 'vue'
import * as THREE from 'three'
import { GLTFLoader } from 'three/addons/loaders/GLTFLoader.js'
import { DRACOLoader } from 'three/addons/loaders/DRACOLoader.js'
import { OrbitControls } from 'three/addons/controls/OrbitControls.js'
import { Back, Hide, View, RefreshLeft } from '@element-plus/icons-vue'
import { buildingCount, colors, isBuilding, key, place } from './useCommunity'

const props = defineProps({ devices: Array, selected: Object })
const emit = defineEmits(['choose'])
const host = ref(),
  surface = ref(),
  labels = ref(),
  pins = ref(true),
  loaded = ref(false),
  failed = ref(false),
  building = ref(0),
  hover = ref(null)
const priority = { 异常: 4, 超时: 3, 延迟: 2, 待上报: 1, 未知: 1, 正常: 0 }
const visible = computed(() => {
  if (!building.value) {
    return Array.from({ length: buildingCount }, (_, i) => {
      const id = i + 1
      const nodes = at(id)
      const text = id + ' 号楼'
      return {
        id,
        anchor: id,
        text,
        title: [text, ...nodes.map((d) => d.device + ' ' + d.state)].join(' · '),
        color: nodes[0]?.color || colors.未知,
        chosen: props.selected?.building === id,
      }
    })
  }
  return props.devices
    .filter((d) => d.building === building.value)
    .map((d) => ({
      id: key(d),
      anchor: d.floor,
      device: d,
      text: d.floor + ' 层 · ' + d.device + ' · ' + summary(d),
      title: [place(d), d.device, d.name, summary(d), d.state].join(' · '),
      color: d.color,
      chosen: key(d) === key(props.selected),
    }))
})
function summary(d) {
  if (!d.row || !['正常', '异常'].includes(d.state)) return d.state
  const v = d.row.values
  return {
    environment: v.temperature + '℃ / ' + v.humidity + '%',
    meter: v.water + ' m³ / ' + v.electricity + ' kWh',
  }[d.kind]
}
const at = (id) =>
  props.devices
    .filter((d) => (building.value ? d.building === building.value && d.floor === id : d.building === id))
    .sort((a, b) => priority[b.state] - priority[a.state])
const scene = new THREE.Scene(),
  light = new THREE.DirectionalLight(0xfff9ed, 2.35),
  campus = new THREE.Group(),
  floors = new THREE.Group()
const blocks = new Map(),
  levels = new Map(),
  ray = new THREE.Raycaster()
const decoder = new DRACOLoader().setDecoderPath('/draco/').setWorkerLimit(2)
const loader = new GLTFLoader().setDRACOLoader(decoder)
const point = new THREE.Vector3(),
  mouse = new THREE.Vector2()
let camera,
  renderer,
  controls,
  resize,
  frame,
  disposed = false,
  dirty = true,
  pressed,
  focus = 0
let destination, target, startTime
const startPosition = new THREE.Vector3(),
  startTarget = new THREE.Vector3()
const reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)')
function recenter(obj, scale) {
  const box = new THREE.Box3().setFromObject(obj)
  const center = box.getCenter(new THREE.Vector3())
  obj.scale.setScalar(scale)
  obj.position.set(-center.x * scale, -box.min.y * scale, -center.z * scale)
}
function register(group, index, map) {
  const box = new THREE.Box3().setFromObject(group)
  const top = box.getCenter(new THREE.Vector3())
  top.y = box.max.y
  const materials = new Set()
  const clones = new Map()
  group.traverse((mesh) => {
    if (!mesh.isMesh) return
    const orig = mesh.material
    if (!clones.has(orig)) {
      const material = new THREE.MeshPhongMaterial({
        color: map === levels ? 0xb5ceed : 0xb5cde6,
        map: orig.map,
        side: THREE.DoubleSide,
        shininess: 8,
        specular: 0x0c1418,
      })
      materials.add(material)
      clones.set(orig, material)
    }
    mesh.material = clones.get(orig)
  })
  map.set(index, { box, top, materials })
}
function paint() {
  const map = building.value ? levels : blocks
  for (const [id, obj] of map) {
    const devices = at(id)
    const status = devices[0]?.state
    const chosen = building.value ? focus === id : props.selected?.building === id && devices.length
    let tint = devices.length ? 0x627e9b : 0x9eafbf
    if (devices.length && status !== '正常') tint = 0x929da9
    if (chosen || hover.value?.id === id) tint = 0x0d4b97
    if (status === '延迟') tint = 0xb5833d
    if (status === '异常') tint = 0xc44940
    for (const m of obj.materials) m.emissive.setHex(tint)
  }
  dirty = true
}
function size() {
  if (!camera || !host.value) return
  const w = Math.max(1, host.value.clientWidth),
    h = Math.max(1, host.value.clientHeight)
  camera.aspect = w / h
  camera.updateProjectionMatrix()
  renderer.setSize(w, h)
  if (loaded.value) aim(focus)
  dirty = true
}
function aim(id = 0) {
  if (!camera) return
  const aspect = Math.max(0.55, camera.aspect)
  target = new THREE.Vector3(-0.24, 0.67, 0)
  if (building.value) {
    target.set(0, 2.58 + (id ? (id - 3) * 0.1 : 0), 0)
    destination = new THREE.Vector3(6.5, 2.7, 4).normalize().multiplyScalar(Math.max(16.5, 10.8 / aspect))
  } else {
    destination = new THREE.Vector3(2, 13, 14).normalize().multiplyScalar(Math.max(20.5, 31.5 / aspect))
  }
  destination.add(target)
  startTime = performance.now()
  startPosition.copy(camera.position)
  startTarget.copy(controls.target)
  dirty = true
}
function switchView(id, level = 0) {
  building.value = id
  focus = level
  hover.value = null
  campus.visible = !id
  floors.visible = !!id
  // 直达楼层时总览尚未绘制，没有可供楼层材质采样的阴影贴图。
  light.castShadow = campus.visible
  paint()
  aim(level)
}
function reset() {
  switchView(0)
}
function pick(id) {
  if (!building.value && !isBuilding(id)) return
  const d = at(id)[0]
  if (!building.value) switchView(id, d?.floor)
  else {
    focus = id
    aim(id)
    paint()
  }
  if (d) emit('choose', d)
}
function focusDevice(d) {
  if (!d) return
  emit('choose', d)
  pins.value = true
  if (isBuilding(d.building)) switchView(d.building, d.floor)
  else reset()
}
function begin(e) {
  pressed = [e.clientX, e.clientY]
  destination = null
}
function hit(e, click) {
  if (!loaded.value) return
  if (click && pressed && Math.hypot(e.clientX - pressed[0], e.clientY - pressed[1]) > 5) return
  const rect = host.value.getBoundingClientRect(),
    x = e.clientX - rect.left,
    y = e.clientY - rect.top
  mouse.set((x / rect.width) * 2 - 1, 1 - (y / rect.height) * 2)
  ray.setFromCamera(mouse, camera)
  let id = 0,
    nearest = Infinity
  for (const [i, b] of building.value ? levels : blocks) {
    if (ray.ray.intersectBox(b.box, point)) {
      const dist = point.distanceTo(camera.position)
      if (dist < nearest) {
        nearest = dist
        id = i
      }
    }
  }
  surface.value.style.cursor = id ? 'pointer' : 'grab'
  hover.value = id
    ? {
        id,
        x: Math.max(4, Math.min(rect.width - 224, x + 12)),
        y: Math.max(8, Math.min(y + 14, rect.height - 120)),
      }
    : null
  if (click && id) pick(id)
}
function project() {
  const w = host.value.clientWidth,
    h = host.value.clientHeight
  const occupied = []
  const anchors = building.value ? levels : blocks
  visible.value.forEach((pin, i) => {
    const el = labels.value?.children[i]
    if (!el) return
    const anchor = anchors.get(pin.anchor)
    if (!anchor) {
      el.hidden = true
      return
    }
    if (building.value) anchor.box.getCenter(point)
    else point.copy(anchor.top)
    point.project(camera)
    if (point.z > 1 || point.z < 0 || Math.abs(point.x) > 1 || Math.abs(point.y) > 1) {
      el.hidden = true
      return
    }
    const half = el.offsetWidth / 2 || (building.value ? 112 : 36)
    const baseX = ((1 + point.x) * w) / 2
    const baseY = ((1 - point.y) * h) / 2 - (building.value ? 0 : Math.min(18, h * 0.034))
    const x = Math.max(half + 4, Math.min(w - half - 4, baseX))
    for (const step of [0, 1, -1, 2, -2, 3, -3, 4, -4]) {
      const y = Math.max(18, Math.min(h - 18, baseY + step * 36))
      if (occupied.some((p) => Math.abs(p.x - x) < half + p.half + 4 && Math.abs(p.y - y) < 34)) continue
      occupied.push({ x, y, half })
      el.style.left = x + 'px'
      el.style.top = y + 'px'
      el.hidden = false
      return
    }
    el.hidden = true
  })
}
function animate() {
  if (disposed) return
  frame = requestAnimationFrame(animate)
  if (document.hidden) return
  if (destination) {
    const progress = reduceMotion.matches ? 1 : Math.min(1, (performance.now() - startTime) / 400)
    const eased = 1 - (1 - progress) ** 3
    camera.position.lerpVectors(startPosition, destination, eased)
    controls.target.lerpVectors(startTarget, target, eased)
    if (progress === 1) destination = null
    dirty = true
  }
  controls.update()
  if (!dirty) return
  if (campus.visible && !light.shadow.map) renderer.shadowMap.needsUpdate = true
  renderer.render(scene, camera)
  if (pins.value) project()
  dirty = false
}
function free(root) {
  root.traverse((child) => {
    child.geometry?.dispose()
    child.material?.map?.dispose()
    child.material?.dispose()
  })
}
async function init() {
  renderer = new THREE.WebGLRenderer({ alpha: true, antialias: true, powerPreference: 'high-performance' })
  renderer.setPixelRatio(Math.min(window.devicePixelRatio, 1.6))
  surface.value.appendChild(renderer.domElement)
  camera = new THREE.PerspectiveCamera(26, 1, 0.05, 150)
  camera.position.set(4, 10, 13)
  controls = new OrbitControls(camera, renderer.domElement)
  controls.enableDamping = !reduceMotion.matches
  controls.enablePan = false
  controls.minDistance = 3
  controls.maxDistance = 60
  controls.maxPolarAngle = Math.PI * 0.47
  controls.addEventListener('change', () => {
    dirty = true
  })
  controls.addEventListener('start', () => {
    destination = null
  })
  size()
  resize = new ResizeObserver(size)
  resize.observe(host.value)
  light.position.set(-5, 10, 6)
  scene.add(campus, floors, new THREE.HemisphereLight(0xd8ebff, 0x65737b, 1.75), light)
  const [overview, single] = await Promise.all([
    loader.loadAsync('/building.glb'),
    loader.loadAsync('/楼层.glb'),
  ])
  if (disposed) {
    free(overview.scene)
    free(single.scene)
    return
  }
  const model = overview.scene
  const sizeBox = new THREE.Box3().setFromObject(model).getSize(new THREE.Vector3())
  recenter(model, 2.74 / sizeBox.x)
  model.traverse((mesh) => {
    if (mesh.isMesh) mesh.castShadow = true
  })
  for (let i = 0; i < buildingCount; i++) {
    const block = new THREE.Group()
    block.add(model.clone())
    const row = Math.floor(i / 3)
    block.position.set(((i % 3) - 1) * 3.85 + (row === 1 ? 0.25 : -0.1), 0, (1 - row) * 3.65)
    campus.add(block)
    register(block, i + 1, blocks)
  }
  // 楼栋位置固定，只在总览首次绘制时计算地面阴影。
  renderer.shadowMap.enabled = true
  renderer.shadowMap.autoUpdate = false
  light.shadow.mapSize.set(1024, 1024)
  Object.assign(light.shadow.camera, { left: -8, right: 8, top: 8, bottom: -8, far: 32 })
  light.shadow.camera.updateProjectionMatrix()
  const ground = new THREE.Mesh(new THREE.PlaneGeometry(24, 24), new THREE.ShadowMaterial({ opacity: 0.065 }))
  ground.rotation.x = -Math.PI / 2
  ground.receiveShadow = true
  campus.add(ground)
  const plan = single.scene
  const dims = new THREE.Box3().setFromObject(plan).getSize(new THREE.Vector3())
  recenter(plan, 3.8 / Math.max(dims.x, dims.z))
  for (let i = 1; i <= 5; i++) {
    const layer = new THREE.Group()
    layer.add(plan.clone())
    layer.position.y = (i - 1) * 1.12
    floors.add(layer)
    register(layer, i, levels)
  }
  loaded.value = true
  switchView(building.value, focus)
  // 首帧直接展示完整视角，后续定位再过渡。
  startTime = -Infinity
  animate()
}
// 时钟每秒更新，读数文本由 Vue 处理。仅在位置、状态或选择变化时重绘模型。
watch(
  [
    () => props.devices.map((d) => [key(d), d.building, d.floor, d.state].join(':')).join('|'),
    () => key(props.selected),
    pins,
    () => hover.value?.id,
  ],
  paint,
  { flush: 'post' },
)
onMounted(() =>
  init().catch((err) => {
    if (!disposed) {
      failed.value = true
      console.error('本地模型加载失败', err)
    }
  }),
)
onBeforeUnmount(() => {
  disposed = true
  cancelAnimationFrame(frame)
  resize?.disconnect()
  controls?.dispose()
  decoder.dispose()
  light.shadow.dispose()
  free(scene)
  renderer?.dispose()
})
defineExpose({ reset, focusDevice, pick })
</script>

<style scoped>
.scene {
  position: absolute;
  inset: 0;
  display: grid;
  grid-template-rows: auto minmax(0, 1fr) auto;
  background: var(--panel);
}
.viewport {
  position: relative;
  grid-row: 2;
  overflow: hidden;
}
.surface,
.labels {
  position: absolute;
  inset: 0;
}
.surface {
  touch-action: none;
  cursor: grab;
}
.surface :deep(canvas) {
  display: block;
}
.toolbar,
.tools,
.legend,
.legend span,
button {
  display: flex;
  align-items: center;
  gap: 8px;
}
.tools {
  margin-left: auto;
}
.toolbar {
  grid-row: 1;
  justify-content: space-between;
  padding: var(--pad) var(--pad) 0;
  flex-wrap: wrap;
}
h2 {
  font-size: 16px;
  font-weight: 600;
  line-height: 24px;
}
.legend {
  justify-content: center;
  gap: 20px;
  color: var(--secondary);
  font-size: 13px;
  padding: 8px 0 16px;
}
.legend span::before,
.pin i {
  content: '';
  display: block;
  height: 8px;
  width: 8px;
  background: var(--signal);
  border-radius: 50%;
  flex: none;
}
button {
  font: inherit;
  font-size: 13px;
  font-variant-numeric: tabular-nums;
  cursor: pointer;
  color: var(--accent);
  border: 1px solid transparent;
  background: var(--raised);
  padding: 4px 12px;
  border-radius: 8px;
  min-height: 32px;
  gap: 4px;
  transition:
    color var(--feedback),
    background-color var(--feedback);
}
button:hover {
  color: var(--ink);
  background-color: #e1edfb;
}
svg {
  width: 16px;
  height: 16px;
}
.labels {
  pointer-events: none;
}
.pin {
  pointer-events: auto;
  position: absolute;
  transform: translate(-50%, -50%);
  justify-content: center;
  min-height: 0;
  width: max-content;
  max-width: calc(100% - 8px);
  height: 32px;
  border: 1px solid var(--line);
  padding: 0 8px;
  gap: 8px;
  background: var(--panel);
  box-shadow: 0 4px 12px rgb(35 55 72 / 12%);
  color: var(--ink);
  font-size: 12px;
}
.pin.block {
  font-size: 13px;
  font-weight: 600;
  height: 28px;
  gap: 6px;
}
.pin[hidden] {
  display: none;
}
.pin.block::after {
  content: '';
  position: absolute;
  top: 100%;
  width: 1px;
  height: 6px;
  background: var(--signal);
}
.pin span {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.pin.chosen,
.pin:hover {
  border-color: var(--signal);
}
.tip {
  position: absolute;
  z-index: 3;
  pointer-events: none;
  font-size: 12px;
  padding: 8px 12px;
  color: var(--secondary);
  background: var(--panel);
  box-shadow: 0 4px 12px rgb(35 55 72 / 12%);
  border: 1px solid var(--line);
  border-radius: 8px;
  max-width: 216px;
}
.tip b {
  color: var(--ink);
  font-weight: 600;
}
.loader {
  position: absolute;
  inset: 0;
  display: grid;
  place-items: center;
  color: var(--secondary);
}
.fallback {
  position: absolute;
  inset: 16px;
  overflow: auto;
  text-align: center;
}
.fallback strong {
  display: block;
  font-weight: 500;
  margin-bottom: 12px;
}
.fallback button {
  display: inline-flex;
  margin: 4px;
}
@media (max-width: 1280px) {
  button {
    padding-inline: 8px;
    font-size: 12px;
  }
  .tools {
    gap: 4px;
  }
}
@media (max-width: 660px) {
  .pin.block {
    font-size: 12px;
    gap: 4px;
    padding: 0 5px;
    height: 24px;
  }
  .toolbar {
    gap: 4px;
  }
  .tools svg {
    display: none;
  }
  .legend {
    font-size: 12px;
    gap: 12px;
    padding: 4px 0 12px;
  }
  .legend span {
    gap: 4px;
  }
}
</style>
