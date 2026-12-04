<script setup lang="ts">
import SurfaceTransition from "../components/SurfaceTransition.vue"
import { computed, onMounted, ref } from 'vue'
import BudgetBar from '../components/BudgetBar.vue'
import BudgetEditor from '../components/BudgetEditor.vue'
import SmartSelect from '../components/SmartSelect.vue'
import { useSession } from '../composables/useSession'
import { api, type Budget, type ProjectBudget } from '../services/api'
import { formatMinor, parseMinor, today } from '../services/format'

const { canWrite } = useSession()
const month = ref(today().slice(0, 7))
const monthly = ref<Budget | null>(null)
const projects = ref<ProjectBudget[]>([])
const selection = ref('')
const options = computed(() => [{ id: '', name: '全部项目' }, ...projects.value])
const visible = computed(() => projects.value.filter(project => !selection.value || selection.value === project.id))
const editMonthly = ref(false)
const editor = ref<{ id: string; name: string; amount: string } | null>(null)
const loading = ref(true)
const saving = ref(false)
const error = ref('')
const formError = ref('')

const monthLoading = ref(false)
const monthError = ref('')
let monthRequest = 0

async function loadMonth(selected = month.value) {
  if (!/^\d{4}-\d{2}$/.test(selected)) return
  const token = ++monthRequest
  monthLoading.value = true
  monthError.value = ''
  try {
    const budget = await api.budget(selected)
    if (token !== monthRequest) return
    month.value = selected
    monthly.value = budget
  } catch (e) {
    if (token === monthRequest) monthError.value = e instanceof Error ? e.message : '月度预算加载失败'
  } finally {
    if (token === monthRequest) monthLoading.value = false
  }
}

function changeMonth(event: Event) {
  const input = event.target as HTMLInputElement
  const selected = input.value
  input.value = month.value
  if (!monthLoading.value && selected && selected !== month.value) void loadMonth(selected)
}

async function loadProjects() {
  loading.value = true
  error.value = ''
  try {
    projects.value = (await api.projectBudgets()).items
  } catch (e) {
    error.value = e instanceof Error ? e.message : '项目预算加载失败'
  } finally {
    loading.value = false
  }
}

function edit(project?: ProjectBudget) {
  formError.value = ''
  editor.value = project
    ? { id: project.id, name: project.name, amount: (project.amount_minor / 100).toFixed(2) }
    : { id: '', name: '', amount: '' }
}

async function save() {
  const form = editor.value
  if (!form || saving.value) return
  const amount = parseMinor(form.amount)
  if (!form.name.trim() || !amount || amount <= 0) {
    formError.value = '请输入项目名称和有效的预算金额'
    return
  }
  saving.value = true
  formError.value = ''
  try {
    const result = await api.saveProjectBudget(form.id, form.name.trim(), amount)
    if (selection.value) selection.value = result.id
    editor.value = null
    await loadProjects()
  } catch (e) {
    formError.value = e instanceof Error ? e.message : '预算保存失败'
  } finally {
    saving.value = false
  }
}

onMounted(() => { void loadProjects(); void loadMonth() })
</script>

<template>
  <div class="budgets-page">
    <header class="budget-head">
      <div>
        <RouterLink to="/me">返回我的</RouterLink>
        <h1>预算</h1>
      </div>
    </header>
    <section class="budget-section" aria-labelledby="monthly-heading">
      <div class="section-head">
        <h2 id="monthly-heading">月度预算</h2>
        <input :value="month" type="month" aria-label="预算月份" :disabled="monthLoading" :aria-busy="monthLoading" @change="changeMonth" />
      </div>
      <p class="budget-hint">本月全部支出</p>
      <p v-if="monthLoading" class="budget-hint" role="status">正在读取月度预算…</p>
      <p v-if="monthError" class="inline-error" role="alert">{{ monthError }}</p>
      <BudgetBar :budget="monthly" :spent-minor="monthly?.spent_minor ?? 0"
        :editable="canWrite && !!monthly && !monthLoading" @edit="editMonthly = true" />
    </section>

    <section class="budget-section" aria-labelledby="projects-heading">
      <div class="section-head">
        <h2 id="projects-heading">项目预算</h2>
        <button v-if="canWrite" class="btn-primary" type="button" @click="edit()">新增项目</button>
      </div>
      <p class="budget-hint">累计关联支出</p>
      <SmartSelect v-if="projects.length" v-model="selection" :options="options" placeholder="搜索项目预算" />
      <p v-if="error" class="inline-error" role="alert">{{ error }}</p>
      <p v-if="loading" role="status">正在读取预算…</p>
      <p v-else-if="!projects.length && !error" class="budget-hint">还没有项目预算。</p>

      <SurfaceTransition name="flow">
        <form v-if="editor" class="project-editor" @submit.prevent="save">
          <h3>{{ editor.id ? '编辑项目预算' : '新增项目预算' }}</h3>
          <label class="field-label">项目名称
            <input v-model="editor.name" maxlength="80" placeholder="例如 新房装修" :disabled="saving" required />
          </label>
          <label class="field-label">预算金额（元）
            <input v-model="editor.amount" inputmode="decimal" :disabled="saving" required />
          </label>
          <p v-if="formError" class="inline-error" role="alert">{{ formError }}</p>
          <div class="form-actions">
            <button type="button" class="btn-quiet" :disabled="saving" @click="editor = null">取消</button>
            <button type="submit" class="btn-primary" :disabled="saving">{{ saving ? '保存中…' : '保存项目预算' }}</button>
          </div>
        </form>
      </SurfaceTransition>
      <div v-if="visible.length" class="record-table-scroll"><table class="record-table" aria-label="项目预算明细">
        <thead><tr><th>项目</th><th>预算</th><th>已用</th><th>剩余／超出</th><th>进度</th><th v-if="canWrite">操作</th></tr></thead>
        <tbody><tr v-for="project in visible" :key="project.id">
          <th data-label="项目" scope="row"><h3>{{ project.name }}</h3></th>
          <td data-label="预算" class="record-number">{{ formatMinor(project.amount_minor) }}</td>
          <td data-label="已用" class="record-number">{{ formatMinor(project.spent_minor) }}</td>
          <td data-label="剩余／超出">{{ project.spent_minor > project.amount_minor ? '超出' : '剩余' }} {{ formatMinor(Math.abs(project.amount_minor - project.spent_minor)) }}</td>
          <td data-label="进度"><progress :value="Math.min(project.spent_minor, project.amount_minor)" :max="project.amount_minor"
            :aria-label="project.name + '预算使用进度'" /></td>
          <td data-label="操作" v-if="canWrite"><button type="button" class="btn-quiet" @click="edit(project)">编辑</button></td>
        </tr></tbody>
      </table></div>
    </section>
    <SurfaceTransition>
      <BudgetEditor v-if="editMonthly" :month="month" @close="editMonthly = false" @saved="loadMonth()" />
    </SurfaceTransition>
  </div>
</template>

<style scoped>
.budgets-page { display: grid; gap: 18px; max-width: 760px; margin-inline: auto; }
.budget-head h1, .section-head h2, h3 { margin: 0; overflow-wrap: anywhere; }
.budget-head a { color: var(--primary-deep); }
.budget-section { display: grid; gap: 12px; padding: 16px; border: 1px solid var(--border); border-radius: 20px; background: var(--card); }
.section-head { display: flex; justify-content: space-between; align-items: center; gap: 10px; flex-wrap: wrap; }
.budget-hint, dt { margin: 0; color: var(--muted); font-size: .85rem; }
.project-editor { display: grid; gap: 10px; padding: 14px; border-radius: 14px; background: var(--soft); }
progress { width: 100%; min-width: 5rem; accent-color: var(--primary-deep); }
.budget-figures { display: grid; grid-template-columns: repeat(3,minmax(0,1fr)); gap: 8px; margin: 0; }
dd { margin: 2px 0 0; overflow-wrap: anywhere; font-variant-numeric: tabular-nums; }
</style>
