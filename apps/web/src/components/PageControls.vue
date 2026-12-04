<script setup lang="ts">
import { ref, watch } from 'vue'

const props = defineProps<{ page: number; size: number; pages?: number; more?: boolean; busy?: boolean }>()
const emit = defineEmits<{ change: [page: number, size: number] }>()
const target = ref<number | string>(props.page)
watch(() => [props.page, props.size], () => { target.value = props.page })

function jump() {
  const page = Number(target.value)
  if (Number.isInteger(page) && page >= 1 && page <= (props.pages ?? 1000000)) {
    emit('change', page, props.size)
  }
}
</script>

<template>
  <div class="page-controls" role="group" aria-label="分页">
    <label>每页条数
      <select :value="size" :disabled="busy" @change="emit('change', 1, Number(($event.target as HTMLSelectElement).value))">
        <option v-for="count in [5, 10, 12, 20, 50]" :key="count" :value="count">{{ count }}</option>
      </select>
    </label>
    <button type="button" class="btn-quiet" :disabled="busy || page <= 1" @click="emit('change', page - 1, size)">上一页</button>
    <span role="status">{{ pages === undefined ? '第 ' + page : page + ' / ' + pages }} 页</span>
    <button type="button" class="btn-quiet" :disabled="busy || (pages === undefined ? !more : page >= pages)" @click="emit('change', page + 1, size)">下一页</button>
    <label>跳到
      <input v-model.number="target" type="number" min="1" :max="pages ?? 1000000" :disabled="busy"
        aria-label="跳到页码" @keydown.enter.prevent="jump">
    </label>
    <button type="button" class="btn-quiet" :disabled="busy" @click="jump">跳转</button>
  </div>
</template>

<style scoped>
.page-controls { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; padding-block: 8px; }
.page-controls label { display: inline-flex; align-items: center; gap: 6px; }
.page-controls input { width: 6em; }
</style>
