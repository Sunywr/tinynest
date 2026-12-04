<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { X } from 'lucide-vue-next'
import { api, type AuditLog } from '../services/api'

const emit = defineEmits<{ close: [] }>()
const logs = ref<AuditLog[]>([])
const loading = ref(true)
const error = ref('')

async function load() {
  loading.value = true
  error.value = ''
  try {
    logs.value = (await api.auditLogs(50)).items
  } catch (e) {
    error.value = e instanceof Error ? e.message : '审计日志加载失败'
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="sheet-backdrop form-backdrop" @click.self="emit('close')">
    <section class="sheet form-sheet wide-sheet" role="dialog" aria-modal="true" aria-labelledby="audit-title">
      <header class="sheet-header">
        <h2 id="audit-title" class="sheet-title">审计日志</h2>
        <button type="button" class="icon-btn" aria-label="关闭审计日志" @click="emit('close')"><X :size="20" /></button>
      </header>
      <div class="form-body">
        <p v-if="error" class="inline-error" role="alert">{{ error }}</p>
        <p v-if="loading" class="inline-notice" role="status">正在加载审计日志…</p>
        <div v-else-if="logs.length" class="record-table-scroll"><table class="record-table" aria-label="审计记录">
          <thead><tr><th>时间</th><th>操作</th><th>操作人</th><th>对象</th></tr></thead>
          <tbody><tr v-for="log in logs" :key="log.id">
            <td data-label="时间">{{ log.created_at }}</td><th data-label="操作" scope="row">{{ log.action }}</th><td data-label="操作人">{{ log.actor }}</td>
            <td data-label="对象">{{ log.entity }}{{ log.entity_id ? ` #${log.entity_id}` : '' }}</td>
          </tr></tbody>
        </table></div>
        <p v-else class="editor-empty">暂无审计记录</p>
        <p class="form-hint">审计日志为只读，按当前家庭隔离。</p>
      </div>
    </section>
  </div>
</template>
