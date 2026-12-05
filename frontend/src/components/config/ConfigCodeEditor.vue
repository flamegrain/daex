<script setup lang="ts">
import { ref, shallowRef, onBeforeUnmount } from 'vue'
import { AlertTriangle, Crosshair } from 'lucide-vue-next'
import { t } from '../../composables/useSettings'
import { loadCodeMirror, type CodeMirrorBundle, type LazyEditorView } from '../../utils/codeMirrorLoader'
import { findErrorLineInContent, type ErrorLineInfo } from './types'

const props = defineProps<{
  visible: boolean
  content: string
  errorLineInfo: ErrorLineInfo | null
  activeSyntaxError: ErrorLineInfo | null
}>()

const emit = defineEmits<{
  (e: 'update:content', val: string): void
  (e: 'dirty'): void
  (e: 'update:activeSyntaxError', val: ErrorLineInfo | null): void
}>()

const editorContainer = ref<HTMLDivElement | null>(null)
const editorView = shallowRef<LazyEditorView | null>(null)
let cmBundle: CodeMirrorBundle | null = null

async function initEditor(content: string) {
  if (!editorContainer.value) return
  const cm = cmBundle || (cmBundle = await loadCodeMirror())
  if (!editorContainer.value) return

  if (editorView.value) {
    editorView.value.destroy()
    editorView.value = null
  }
  editorContainer.value.innerHTML = ''

  const textToLoad = content ?? props.content ?? ''

  const startState = cm.EditorState.create({
    doc: textToLoad,
    extensions: [
      cm.lineNumbers(),
      cm.history(),
      cm.keymap.of([...cm.defaultKeymap, ...cm.historyKeymap]),
      cm.syntaxHighlighting(cm.defaultHighlightStyle, { fallback: true }),
      cm.errorLineField,
      cm.EditorView.updateListener.of((update) => {
        if (update.docChanged) {
          const nextDoc = update.state.doc.toString()
          emit('update:content', nextDoc)
          emit('dirty')
          if (props.activeSyntaxError) {
            const rechecked = findErrorLineInContent(nextDoc, props.activeSyntaxError.message)
            if (rechecked) {
              emit('update:activeSyntaxError', rechecked)
              if (editorView.value && rechecked.line && cmBundle) {
                const doc = editorView.value.state.doc
                const validLine = Math.min(rechecked.line, doc.lines)
                editorView.value.dispatch({ effects: cmBundle.setErrorLineEffect.of(validLine) })
              }
            }
          }
        }
      }),
      cm.EditorView.theme({
        '&': {
          height: '100%',
          fontSize: 'var(--fs-sm)',
          lineHeight: '20px',
          fontFamily: 'var(--font-mono)',
          fontVariantLigatures: 'none',
          backgroundColor: 'var(--bg-code)',
          color: 'var(--text-2)',
        },
        '.cm-content': { padding: '8px 0' },
        '.cm-line': { padding: '0 12px', lineHeight: '20px' },
        '.cm-gutters': {
          backgroundColor: 'var(--bg-code)',
          color: 'var(--text-3)',
          fontSize: 'var(--fs-xs)',
          borderRight: '1px solid var(--border)',
        },
        '.cm-activeLine': { backgroundColor: 'var(--bg-hover)' },
        '.cm-activeLineGutter': { backgroundColor: 'var(--bg-hover)', color: 'var(--text-2)' },
      }),
    ],
  })

  editorView.value = new cm.EditorView({
    state: startState,
    parent: editorContainer.value,
  })

  if (props.errorLineInfo?.line) {
    setTimeout(() => {
      void highlightErrorLineInEditor(props.errorLineInfo?.line)
    }, 40)
  }
}

function setEditorText(text: string) {
  const isAttached = !!(editorView.value && editorContainer.value && editorContainer.value.contains(editorView.value.dom))
  if (!isAttached) {
    if (editorContainer.value) {
      void initEditor(text)
    }
    return
  }
  const curr = editorView.value!.state.doc.toString()
  if (curr !== text) {
    editorView.value!.dispatch({
      changes: { from: 0, to: curr.length, insert: text },
    })
  }
}

async function highlightErrorLineInEditor(lineNum?: number | null) {
  const cm = cmBundle || (cmBundle = await loadCodeMirror())
  if (!editorView.value) {
    if (editorContainer.value) {
      await initEditor(props.content)
    }
    if (!editorView.value) return
  }
  const view = editorView.value
  if (!lineNum || lineNum < 1) {
    view.dispatch({ effects: cm.setErrorLineEffect.of(null) })
    return
  }
  const doc = view.state.doc
  const clampedLine = Math.min(Math.max(1, lineNum), doc.lines)
  const lineObj = doc.line(clampedLine)
  view.dispatch({
    effects: [
      cm.setErrorLineEffect.of(clampedLine),
      cm.EditorView.scrollIntoView(lineObj.from, { y: 'center' }),
    ],
    selection: { anchor: lineObj.from },
  })
  view.focus()
}

function destroy() {
  if (editorView.value) {
    editorView.value.destroy()
    editorView.value = null
  }
}

onBeforeUnmount(() => {
  destroy()
})

defineExpose({
  initEditor,
  setEditorText,
  highlightErrorLineInEditor,
  destroy,
})
</script>

<template>
  <div v-show="visible" class="editor-wrapper">
    <div v-if="errorLineInfo && errorLineInfo.line" class="code-editor-error-banner">
      <div class="banner-body-text">
        <AlertTriangle :size="16" class="text-danger flex-shrink-0" />
        <span class="font-bold text-danger flex-shrink-0">{{ t('config.code_error_line_tip', { line: errorLineInfo.line }) }}：</span>
        <span class="banner-error-msg mono" :title="errorLineInfo.message">{{ errorLineInfo.message }}</span>
      </div>
      <button class="btn btn-xs btn-outline-danger btn-jump" @click="highlightErrorLineInEditor(errorLineInfo.line)">
        <Crosshair :size="13" />
        <span>{{ t('config.code_btn_jump_error') }}</span>
      </button>
    </div>
    <div ref="editorContainer" class="editor-host"></div>
  </div>
</template>
