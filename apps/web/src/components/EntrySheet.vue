<script setup lang="ts">
import SurfaceTransition from "./SurfaceTransition.vue"
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { X } from 'lucide-vue-next'
import { request } from '../services/api'
import AmountKeypad from './AmountKeypad.vue'
import CategoryEditor from './CategoryEditor.vue'
import CategoryGrid from './CategoryGrid.vue'
import ConfirmSheet from './ConfirmSheet.vue'
import DatePicker from './DatePicker.vue'
import SmartSelect from './SmartSelect.vue'
import type { Transaction, TransactionType } from '../services/api'
import { today } from '../services/format'
import { useEntryForm } from '../composables/useEntryForm'
import { useEntrySheet } from '../composables/useEntrySheet'

const props = withDefaults(defineProps<{
  transaction?: Transaction | null
  copySource?: Transaction | null
  presetType?: string
  presetAccountId?: string
  presetDate?: string
}>(), { transaction: null, presetType: '' })
const emit = defineEmits<{ close: []; saved: [transaction: Transaction | null] }>()

const entrySheet = useEntrySheet()
const form = useEntryForm({
  transaction: () => props.transaction,
  copySource: () => props.copySource,
  presetType: () => props.presetType,
  presetAccountId: () => props.presetAccountId,
  presetDate: () => props.presetDate,
  onSaved: transaction => {
    entrySheet.notifySaved()
    emit('saved', transaction)
  },
})
const {
  type, amount, note, date, accountId, toAccountId, categoryId, memberId, budgetId, budgetOptions,
  loading, saving, error, offline, isEdit, display, activeCategories,
  accountOptions, memberOptions, accountMissing, categoryMissing, canSave, dirty,
  selectType, press, backspace, save, load, reloadCategories,
} = form
const hasMultipleMembers = form.session.hasMultipleMembers
const tagPattern = /(?:^|\s)[#＃]([\p{L}\p{M}\p{N}_-]+)/gu
const tagField = ref<HTMLInputElement | null>(null)
const tagDraft = ref('')
const tagError = ref('')
const tagSearchError = ref(false)
const tagSuggestions = ref<{ tag: string; count: number }[]>([])
let tagTimer: ReturnType<typeof setTimeout> | undefined
let tagRequest: AbortController | undefined

const noteTags = computed(() => {
  const tags = new Map<string, string>()
  for (const match of note.value.matchAll(tagPattern)) {
    const tag = match[1]
    if (!tags.has(tag.toLowerCase())) tags.set(tag.toLowerCase(), tag)
  }
  return [...tags.values()]
})
const availableTags = computed(() => {
  const selected = new Set(noteTags.value.map(tag => tag.toLowerCase()))
  return tagSuggestions.value.filter(item => !selected.has(item.tag.toLowerCase()))
})

function setTags(values: string[]) {
  tagError.value = ''
  const tags = new Map<string, string>()
  for (const value of values) {
    const tag = value.trim().replace(/^[#＃]+/, '')
    if (!/^[\p{L}\p{M}\p{N}_-]+$/u.test(tag)) {
      tagError.value = '标签可包含文字、数字、下划线和连字符'
      return false
    }
    const key = tag.toLowerCase()
    if (!tags.has(key)) tags.set(key, tag)
  }
  const text = note.value.replace(tagPattern, '').trim()
  const next = [text, ...[...tags.values()].map(tag => `#${tag}`)].filter(Boolean).join(' ')
  if ([...next].length > 200) {
    tagError.value = '备注和标签合计最多 200 个字符'
    return false
  }
  note.value = next
  return true
}

function cancelTagSearch() {
  clearTimeout(tagTimer)
  tagRequest?.abort()
  tagSuggestions.value = []
  tagSearchError.value = false
}

function searchTags(value: string) {
  tagDraft.value = value
  tagError.value = ''
  cancelTagSearch()
  tagTimer = setTimeout(async () => {
    const controller = new AbortController()
    tagRequest = controller
    try {
      const result = await request<{ items: { tag: string; count: number }[] }>(
        `/transaction-tags?q=${encodeURIComponent(value)}`, { signal: controller.signal },
      )
      if (!controller.signal.aborted) tagSuggestions.value = result.items
    } catch {
      if (!controller.signal.aborted) tagSearchError.value = true
    }
  }, 180)
}

function selectTag(tag: string) {
  if (!setTags([...noteTags.value, tag])) return
  tagDraft.value = ''
  cancelTagSearch()
  void nextTick(() => tagField.value?.focus())
}

function onTagEnter(event: KeyboardEvent) {
  if (event.isComposing) return
  event.preventDefault()
  if (tagDraft.value.trim()) selectTag(tagDraft.value)
}

function saveEntry() {
  if (tagError.value) return
  if (tagDraft.value.trim() && !setTags([...noteTags.value, tagDraft.value])) return
  void save()
}
const TYPES: { key: TransactionType; label: string }[] = [
  { key: 'expense', label: '支出' },
  { key: 'income', label: '收入' },
  { key: 'transfer', label: '转账' },
]

const categoryEditor = ref(false)

function onAmountInput(event: Event) {
  form.setAmount((event.target as HTMLInputElement).value)
  void nextTick(() => {
    const field = amountBox.value as unknown as HTMLInputElement | null
    if (field && field.value !== amount.value) field.value = amount.value
  })
}
const closeConfirm = ref(false)
const panel = ref<HTMLElement | null>(null)
const amountBox = ref<HTMLElement | null>(null)

function requestClose() {
  if (saving.value) return
  if (dirty.value || tagDraft.value.trim()) {
    closeConfirm.value = true
    return
  }
  emit('close')
}

function focusables(): HTMLElement[] {
  return Array.from(panel.value?.querySelectorAll<HTMLElement>(
    'button:not([disabled]), [href], input:not([disabled]), select, textarea, [tabindex]:not([tabindex="-1"])',
  ) ?? [])
}

function onKeydown(event: KeyboardEvent) {
  // Nested sheets (category editor / close confirmation) own their keyboard handling.
  if (categoryEditor.value || closeConfirm.value) return
  if (event.key === 'Escape') {
    event.preventDefault()
    requestClose()
    return
  }
  if (event.key === 'Tab') {
    const list = focusables()
    if (!list.length) return
    const first = list[0]
    const last = list[list.length - 1]
    if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last.focus() }
    else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus() }
    return
  }
  if (event.key === 'Enter' && !event.isComposing && !event.defaultPrevented && !saving.value && (event.target as HTMLElement)?.tagName !== 'BUTTON') {
    event.preventDefault()
    saveEntry()
  }
}

onMounted(async () => {
  document.body.classList.add('no-scroll')
  window.addEventListener('keydown', onKeydown)
  await load()
  await nextTick()
  // Opening the on-screen keyboard unprompted is intrusive on phones, so only
  // focus the amount field where a hardware pointer or keyboard is likely.
  if (window.matchMedia?.('(pointer: fine)').matches) amountBox.value?.focus()
})
onBeforeUnmount(() => {
  document.body.classList.remove('no-scroll')
  window.removeEventListener('keydown', onKeydown)
  cancelTagSearch()
})
</script>

<template>
  <div class="sheet-backdrop entry-backdrop" @click.self="requestClose">
    <section ref="panel" class="sheet entry-sheet" role="dialog" aria-modal="true" aria-labelledby="entry-title">
      <header class="entry-head">
        <h2 id="entry-title" class="sr-only">{{ isEdit ? '更正流水' : props.copySource ? '复制流水' : '记一笔' }}</h2>
        <div v-sliding-highlight="'.segmented-btn'" class="segmented" role="tablist" aria-label="记账类型">
          <button v-for="option in TYPES" :key="option.key" type="button" role="tab" class="segmented-btn"
            :class="{ active: type === option.key }" :aria-selected="type === option.key" :disabled="saving"
            @click="selectType(option.key)">{{ option.label }}</button>
        </div>
        <button type="button" class="icon-btn entry-close" aria-label="关闭记账" :disabled="saving" @click="requestClose">
          <X :size="20" aria-hidden="true" />
        </button>
      </header>

      <div class="amount-display">
        <span class="amount-currency" aria-hidden="true">¥</span>
        <input ref="amountBox" class="amount-value amount-input" type="text" inputmode="decimal"
          autocomplete="off" enterkeyhint="done" :value="amount" :disabled="loading || saving"
          :aria-label="`金额 ${display} 元`" @input="onAmountInput" @keydown.enter.prevent="saveEntry" />
      </div>

      <p v-if="loading" class="entry-loading" role="status">正在加载分类与账户…</p>

      <template v-else>
        <div v-if="type !== 'transfer'" :key="type" class="entry-categories flow-in">
          <CategoryGrid v-model="categoryId" :categories="activeCategories" @edit="categoryEditor = true" />
          <p v-if="categoryMissing" class="entry-hint" role="status">
            还没有可用分类。点「编辑」进入分类管理，先添加一个分类。
          </p>
        </div>

        <div class="entry-meta">
            <label v-if="type === 'expense' && budgetOptions.length > 1" class="meta-row">
              <span class="meta-label">项目预算</span>
            <SmartSelect v-model="budgetId" class="meta-control" :options="budgetOptions"
              placeholder="搜索项目预算" :disabled="saving" />
          </label>
          <label class="meta-row">
            <span class="meta-label">备注</span>
            <input v-model="note" class="meta-control meta-input" maxlength="200" placeholder="写点什么…"
              :disabled="saving" @keydown.enter.prevent="saveEntry" />
          </label>
          <div class="meta-row">
            <label class="meta-label" for="entry-tags">标签</label>
            <div class="meta-control tag-control" @keydown.enter.stop>
              <div class="tag-input">
                <button v-for="tag in noteTags" :key="tag" type="button" :disabled="saving"
                  :aria-label="`删除标签 ${tag}`" @click="setTags(noteTags.filter(value => value !== tag))">
                  {{ tag }} <X :size="12" aria-hidden="true" />
                </button>
                <input id="entry-tags" ref="tagField" :value="tagDraft" :disabled="saving" maxlength="200"
                  placeholder="输入标签，按回车添加"
                  @input="searchTags(($event.target as HTMLInputElement).value)"
                  @focus="searchTags(tagDraft)" @keydown.enter="onTagEnter" />
              </div>
              <div v-if="availableTags.length" class="tag-options" aria-label="历史标签">
                <button v-for="item in availableTags" :key="item.tag" type="button" :disabled="saving"
                  @mousedown.prevent @click="selectTag(item.tag)">{{ item.tag }} · {{ item.count }} 次</button>
              </div>
              <p v-if="tagError" class="tag-feedback" role="alert">{{ tagError }}</p>
              <p v-else-if="tagSearchError" class="tag-feedback" role="status">历史标签暂时无法加载</p>
            </div>
          </div>
          <div class="meta-row">
            <span class="meta-label">日期</span>
            <DatePicker v-model="date" :max="today()" class="meta-control" />
          </div>
          <div class="meta-row">
            <span class="meta-label">{{ type === 'transfer' ? '从账户' : '账户' }}</span>
            <SmartSelect v-model="accountId" class="meta-control" :options="accountOptions" placeholder="选择账户" :disabled="saving" />
          </div>
          <div v-if="type === 'transfer'" class="meta-row flow-in">
            <span class="meta-label">到账户</span>
            <SmartSelect v-model="toAccountId" class="meta-control" :options="accountOptions" placeholder="选择转入账户" :disabled="saving" />
          </div>
          <div v-if="hasMultipleMembers" class="meta-row">
            <span class="meta-label">成员</span>
            <SmartSelect v-model="memberId" class="meta-control" :options="memberOptions" placeholder="选择成员" :disabled="saving" />
          </div>
          <p v-if="accountMissing" class="entry-hint" role="status">还没有账户，先到「资产」创建一个账户。</p>
          <p v-if="type === 'transfer' && accountId && toAccountId && accountId === toAccountId" class="entry-hint error">
            转出与转入账户不能相同。
          </p>
        </div>

        <div v-if="error" class="entry-error" role="alert">
          <span>{{ error }}</span>
          <button v-if="!offline" type="button" class="error-retry" @click="saveEntry">重试</button>
        </div>

        <AmountKeypad :disabled="offline" :busy="saving"
          :done-label="isEdit ? '保存更正' : '完成'" @press="press" @back="backspace" @done="saveEntry" />
      </template>

      <SurfaceTransition>
        <CategoryEditor v-if="categoryEditor" :initial-kind="type === 'income' ? 'income' : 'expense'"
        @close="categoryEditor = false" @saved="reloadCategories" />
      </SurfaceTransition>
    </section>
    <ConfirmSheet :open="closeConfirm" title="放弃这笔记录？" message="这笔记录还没有保存，关闭后需要重新输入。"
      confirm-label="放弃并关闭" cancel-label="继续记账" danger
      @confirm="closeConfirm = false; emit('close')" @cancel="closeConfirm = false" />
  </div>
</template>

<style scoped>
.tag-control {
  min-width: 0;

}
.tag-input { display: flex; flex-wrap: wrap; gap: .25rem; }
.tag-input input { flex: 1; min-width: 9rem; }
.tag-input button { display: inline-flex; align-items: center; gap: .25rem; }
.tag-options { display: flex; flex-wrap: wrap; gap: .25rem; margin-top: .25rem; }
.tag-input button, .tag-options button {
  border: 1px solid var(--border);
  background: var(--bg);
  color: inherit;
  border-radius: 999px;
  padding: .2rem .55rem;
  text-align: start;
  overflow-wrap: anywhere;
}
.tag-feedback { margin: .3rem 0 0; font-size: .8rem; }
</style>
