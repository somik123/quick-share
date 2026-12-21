<script setup>
import { onBeforeUnmount, computed } from 'vue'
import { useEditor, EditorContent } from '@tiptap/vue-3'
import StarterKit from '@tiptap/starter-kit'
import Image from '@tiptap/extension-image'
import { renderPlain } from '../lib/markdown.js'
import { htmlToMarkdown } from '../lib/richtext.js'

// The formatted ("rich") editor. It works in HTML; Markdown goes in and out through
// setMarkdown / getMarkdown. Pasted files are handed to the parent (paste-files).
const props = defineProps({
  placeholder: { type: String, default: '' },
  topic: { type: String, required: true },
})
const emit = defineEmits(['paste-files', 'submit'])

const LANGS = ['', 'bash', 'c', 'cpp', 'csharp', 'css', 'go', 'html', 'java', 'javascript', 'json', 'kotlin', 'markdown',
  'php', 'python', 'ruby', 'rust', 'sql', 'swift', 'typescript', 'xml', 'yaml']

const filesFrom = (dt) => Array.from(dt?.files || [])

const editor = useEditor({
  extensions: [
    StarterKit.configure({
      heading: { levels: [1, 2, 3] },
      link: {
        openOnClick: false,
        autolink: true,
        HTMLAttributes: { rel: 'noopener noreferrer nofollow', target: null },
        isAllowedUri: (url) => /^(https?:|mailto:|\/api\/|blob:)/i.test(url),
      },
    }),
    Image.configure({ inline: false, allowBase64: false }),
  ],
  editorProps: {
    attributes: { class: 'form-control-plaintext px-2', 'aria-label': 'Message' },
    handlePaste: (_view, event) => {
      const files = filesFrom(event.clipboardData)
      if (!files.length) return false
      emit('paste-files', files)
      return true
    },
    handleDrop: (_view, event) => {
      const files = filesFrom(event.dataTransfer)
      if (!files.length) return false
      event.preventDefault()
      emit('paste-files', files)
      return true
    },
    handleKeyDown: (_view, event) => {
      if (event.key === 'Enter' && (event.ctrlKey || event.metaKey)) {
        emit('submit')
        return true
      }
      return false
    },
  },
})

onBeforeUnmount(() => editor.value?.destroy())

const isEmpty = computed(() => !editor.value || editor.value.isEmpty)
const inCode = computed(() => editor.value?.isActive('codeBlock'))
const codeLang = computed(() => editor.value?.getAttributes('codeBlock').language || '')

const run = (fn) => fn(editor.value.chain().focus()).run()
const active = (name, attrs) => editor.value?.isActive(name, attrs)

function setLink() {
  const prev = editor.value.getAttributes('link').href || ''
  const url = window.prompt('Link address (https://…)', prev)
  if (url === null) return
  if (url.trim() === '') run((c) => c.extendMarkRange('link').unsetLink())
  else if (/^(https?:\/\/|mailto:)/i.test(url.trim())) run((c) => c.extendMarkRange('link').setLink({ href: url.trim() }))
  else window.alert('Links must start with https://, http:// or mailto:')
}

function setLang(e) {
  run((c) => c.updateAttributes('codeBlock', { language: e.target.value || null }))
}

defineExpose({
  getMarkdown: (urlToId) => htmlToMarkdown(editor.value?.getHTML() || '', urlToId),
  setMarkdown: (md, local) => editor.value?.commands.setContent(renderPlain(md, { topic: props.topic, local }), { emitUpdate: false }),
  insertImage: (src, alt) => run((c) => c.setImage({ src, alt })),
  insertLink: (href, text) =>
    run((c) => c.insertContent({ type: 'text', text, marks: [{ type: 'link', attrs: { href } }] }).insertContent(' ')),
  clear: () => editor.value?.commands.clearContent(),
  focus: () => editor.value?.commands.focus(),
  isEmpty: () => isEmpty.value,
})
</script>

<template>
  <div>
    <div v-if="editor" class="toolbar btn-toolbar gap-1 mb-1" role="toolbar" aria-label="Formatting">
      <div class="btn-group btn-group-sm">
        <button type="button" class="btn btn-outline-secondary" :class="{ active: active('bold') }" title="Bold (Ctrl+B)"
          aria-label="Bold" @click="run((c) => c.toggleBold())"><i class="bi bi-type-bold"></i></button>
        <button type="button" class="btn btn-outline-secondary" :class="{ active: active('italic') }" title="Italic (Ctrl+I)"
          aria-label="Italic" @click="run((c) => c.toggleItalic())"><i class="bi bi-type-italic"></i></button>
        <button type="button" class="btn btn-outline-secondary" :class="{ active: active('underline') }"
          title="Underline (Ctrl+U)" aria-label="Underline" @click="run((c) => c.toggleUnderline())"><i class="bi bi-type-underline"></i></button>
        <button type="button" class="btn btn-outline-secondary" :class="{ active: active('strike') }" title="Strikethrough"
          aria-label="Strikethrough" @click="run((c) => c.toggleStrike())"><i class="bi bi-type-strikethrough"></i></button>
      </div>
      <div class="btn-group btn-group-sm">
        <button type="button" class="btn btn-outline-secondary" :class="{ active: active('code') }" title="Inline code"
          aria-label="Inline code" @click="run((c) => c.toggleCode())"><i class="bi bi-code"></i></button>
        <button type="button" class="btn btn-outline-secondary" :class="{ active: active('codeBlock') }" title="Code block"
          aria-label="Code block" @click="run((c) => c.toggleCodeBlock())"><i class="bi bi-code-square"></i></button>
      </div>
      <div class="btn-group btn-group-sm">
        <button type="button" class="btn btn-outline-secondary" :class="{ active: active('heading', { level: 2 }) }"
          title="Heading" aria-label="Heading" @click="run((c) => c.toggleHeading({ level: 2 }))"><i class="bi bi-type-h2"></i></button>
        <button type="button" class="btn btn-outline-secondary" :class="{ active: active('bulletList') }" title="Bullet list"
          aria-label="Bullet list" @click="run((c) => c.toggleBulletList())"><i class="bi bi-list-ul"></i></button>
        <button type="button" class="btn btn-outline-secondary" :class="{ active: active('orderedList') }"
          title="Numbered list" aria-label="Numbered list" @click="run((c) => c.toggleOrderedList())"><i class="bi bi-list-ol"></i></button>
        <button type="button" class="btn btn-outline-secondary" :class="{ active: active('blockquote') }" title="Quote"
          aria-label="Quote" @click="run((c) => c.toggleBlockquote())"><i class="bi bi-quote"></i></button>
        <button type="button" class="btn btn-outline-secondary" :class="{ active: active('link') }" title="Link"
          aria-label="Link" @click="setLink"><i class="bi bi-link-45deg"></i></button>
      </div>
      <select v-if="inCode" class="form-select form-select-sm w-auto" :value="codeLang" aria-label="Code language"
        @change="setLang">
        <option v-for="l in LANGS" :key="l" :value="l">{{ l || 'auto' }}</option>
      </select>
      <slot name="toolbar-end" />
    </div>
    <div class="rich-editor form-control position-relative p-1" @click="editor?.commands.focus()">
      <div v-if="isEmpty" class="position-absolute text-body-secondary px-2 py-1 pe-none">{{ placeholder }}</div>
      <EditorContent :editor="editor" />
    </div>
  </div>
</template>
