<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { api, type UserProfile } from '../services/api'
import { today } from '../services/format'
import DatePicker from './DatePicker.vue'
import { dismissNativeDialog, isOutsideDialog } from './nativeDialogMotion'

const props = defineProps<{ profile: UserProfile; userId?: string }>()
const emit = defineEmits<{ close: []; saved: [message: string, profileChanged: boolean] }>()
const dialog = ref<HTMLDialogElement | null>(null)
const busy = ref(false)
const processingAvatar = ref(false)
const error = ref('')
const draft = reactive({
  name: props.profile.member_name || props.profile.username,
  avatar: props.profile.avatar || '',
  birthday: props.profile.birthday || '',
  payday: props.profile.payday ?? '',
  email: props.profile.email || '',
})
const avatarImage = computed(() => draft.avatar.startsWith('data:image/jpeg;base64,'))

onMounted(() => dialog.value?.showModal())

async function closeProfile() {
  if (!busy.value && await dismissNativeDialog(dialog.value)) emit('close')
}

function onBackdrop(event: MouseEvent) {
  if (isOutsideDialog(event)) void closeProfile()
}

async function submit(action: () => Promise<unknown>, message: string, profileChanged: boolean) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    await action()
    await dismissNativeDialog(dialog.value)
    emit('saved', message, profileChanged)
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  } finally {
    busy.value = false
  }
}

function saveProfile() {
  if (processingAvatar.value) return
  const name = draft.name.trim()
  const body = {
    ...(name === (props.profile.member_name || props.profile.username) ? {} : { name }),
    avatar: draft.avatar || null,
    birthday: draft.birthday || null,
    payday: Number(draft.payday) || null,

  }
  void submit(() => props.userId ? api.updateUserProfile(props.userId, body) : api.updateMyProfile(body), '资料已保存', true)
}

async function uploadAvatar(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  error.value = ''
  if (file.size > 10 * 1024 * 1024) {
    error.value = '头像图片须小于或等于 10 MB'
    return
  }
  processingAvatar.value = true
  try {
    const bitmap = await createImageBitmap(file)
    try {
      const canvas = document.createElement('canvas')
      canvas.width = canvas.height = 64
      const context = canvas.getContext('2d')
      if (!context) throw new Error()
      const side = Math.min(bitmap.width, bitmap.height)
      context.fillStyle = '#fffefa'
      context.fillRect(0, 0, 64, 64)
      context.drawImage(bitmap, (bitmap.width - side) / 2, (bitmap.height - side) / 2, side, side, 0, 0, 64, 64)
      draft.avatar = canvas.toDataURL('image/jpeg', 0.85)
    } finally {
      bitmap.close()
    }
  } catch {
    error.value = '无法读取图片，请选择其他图片'
  } finally {
    processingAvatar.value = false
  }
}

</script>

<template>
  <dialog ref="dialog" class="profile-dialog" aria-labelledby="profile-heading"
    @cancel.self.prevent="closeProfile" @click.self="onBackdrop">
    <div class="profile-heading">
      <h2 id="profile-heading">{{ userId ? '编辑用户资料' : '个人资料' }}</h2>
      <button class="ghost" type="button" :disabled="busy" @click="closeProfile">关闭</button>
    </div>
    <p>登录用户名 <strong>{{ profile.username }}</strong></p>
    <form class="profile-fields" @submit.prevent="saveProfile">
      <label>姓名 <input v-model="draft.name" required /></label>
      <div class="profile-avatar">
        <img v-if="avatarImage" :src="draft.avatar" width="64" height="64" alt="头像预览" />
        <button v-if="avatarImage" class="ghost" type="button" :disabled="busy || processingAvatar" @click="draft.avatar = ''">移除图片</button>
      </div>
      <label v-if="!avatarImage">头像（文字或表情） <input v-model="draft.avatar" :disabled="busy || processingAvatar" /></label>
      <label>上传头像图片 <input type="file" accept="image/*" :disabled="busy || processingAvatar" @change="uploadAvatar" /></label>
      <label>生日 <DatePicker v-model="draft.birthday" min="1900-01-01" :max="today()" open-on-click /></label>
      <label>每月发薪日 <input v-model="draft.payday" type="number" min="1" max="31" step="1" inputmode="numeric" /></label>
      <p class="form-hint">发薪日用于「信用卡还款计划」估算发薪日前需准备的现金；月底按当月最后一天处理。</p>
      <label>邮箱 <input v-model="draft.email" readonly type="email" maxlength="254" /></label>
      <button class="primary" :disabled="busy || processingAvatar">保存资料</button>
    </form>
    <p v-if="error" role="alert">{{ error }}</p>
  </dialog>
</template>

<style scoped>
.profile-dialog{width:min(420px,calc(100% - 32px));max-height:calc(100dvh - 32px);box-sizing:border-box;background:var(--card);color:var(--text);border:1px solid var(--border);border-radius:var(--radius);padding:22px;box-shadow:var(--shadow);}
.profile-dialog::backdrop{background:rgba(62,48,40,.34);}
.profile-heading{display:flex;align-items:center;justify-content:space-between;gap:12px;}
.profile-heading h2{margin:0;font-size:20px;}
.profile-fields,.profile-fields label{display:grid;gap:8px;}
.profile-fields{gap:12px;}
.profile-fields label{color:var(--text);font-size:14px;font-weight:600;}
.profile-fields input{width:100%;min-width:0;font:inherit;font-size:16px;font-weight:400;color:var(--text);background:var(--card);border:1px solid var(--border);border-radius:11px;padding:10px 12px;}
.profile-fields input:focus-visible{outline:3px solid var(--primary);outline-offset:1px;}
.profile-fields input[type="file"]{padding:5px;color:var(--muted);font-size:14px;}
.profile-fields input::file-selector-button{min-height:44px;margin-inline-end:10px;padding:8px 12px;border:1px solid var(--border);border-radius:10px;background:var(--soft);color:var(--primary-deep);font:inherit;font-weight:600;cursor:pointer;}
.profile-fields input:enabled::file-selector-button:hover{background:var(--primary-pale);}
.profile-fields input:disabled::file-selector-button{opacity:.55;cursor:default;}
.primary,.ghost{min-height:44px;font-size:14px;border-radius:12px;padding:8px 12px;}
.primary{border:0;background:var(--primary);color:#fff;font-weight:700;}
.ghost{border:1px solid var(--border);background:var(--soft);color:var(--primary-deep);}
button:disabled{opacity:.55;}
.profile-avatar{display:flex;align-items:center;gap:12px;}
.profile-avatar:empty{display:none;}
.profile-avatar img{border-radius:14px;}
</style>
