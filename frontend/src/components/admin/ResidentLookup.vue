<template>
  <el-form-item label="住户账号或已绑定手机号" required>
    <el-input
      v-model.trim="identifier"
      placeholder="输入登录账号或已验证手机号"
      :maxlength="32"
      :disabled="disabled"
      clearable
      @update:model-value="clear"
      @keydown.enter.prevent="lookup"
    >
      <template #append>
        <el-button :disabled="disabled || loading || !identifier" @click="lookup">
          {{ loading ? '查找中…' : '查找住户' }}
        </el-button>
      </template>
    </el-input>
    <div v-if="modelValue" role="status" class="resident-result">
      已选 {{ modelValue.real_name || modelValue.username || '住户' }}
      <span v-if="modelValue.account">（{{ modelValue.account }}）</span>
    </div>
    <div v-else-if="error" role="alert" class="resident-error">{{ error }}</div>
  </el-form-item>
</template>

<script setup>
import { ref } from 'vue'
import { lookupResident } from '@/api/admin'

const props = defineProps({
  modelValue: Object,
  disabled: Boolean
})
const emit = defineEmits(['update:modelValue'])
const identifier = ref(props.modelValue?.account || '')
const loading = ref(false)
const error = ref('')

function clear() {
  emit('update:modelValue', null)
  error.value = ''
}

async function lookup() {
  const value = identifier.value
  if (props.disabled || loading.value || !value) return

  clear()
  loading.value = true
  try {
    const resident = await lookupResident(value)
    if (identifier.value === value) emit('update:modelValue', resident)
  } catch (err) {
    if (identifier.value === value) error.value = err.response?.data?.msg || '无法查找住户'
  } finally {
    loading.value = false
  }
}
</script>

<style scoped>
.resident-result, .resident-error { width: 100%; margin-top: 6px; line-height: 1.5; }
.resident-result { color: #2c604a; }
.resident-error { color: #b83437; }
</style>
