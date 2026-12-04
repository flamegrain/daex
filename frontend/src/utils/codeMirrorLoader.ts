/**
 * Lazy loader for CodeMirror 6 modules so ConfigView stays lightweight
 * until the user actually switches to raw Code Mode.
 */
import type { EditorView as EditorViewType, DecorationSet } from '@codemirror/view'
import type { StateEffectType, StateField } from '@codemirror/state'

export interface CodeMirrorBundle {
  EditorState: typeof import('@codemirror/state').EditorState
  EditorView: typeof import('@codemirror/view').EditorView
  lineNumbers: typeof import('@codemirror/view').lineNumbers
  keymap: typeof import('@codemirror/view').keymap
  Decoration: typeof import('@codemirror/view').Decoration
  defaultKeymap: typeof import('@codemirror/commands').defaultKeymap
  history: typeof import('@codemirror/commands').history
  historyKeymap: typeof import('@codemirror/commands').historyKeymap
  syntaxHighlighting: typeof import('@codemirror/language').syntaxHighlighting
  defaultHighlightStyle: typeof import('@codemirror/language').defaultHighlightStyle
  setErrorLineEffect: StateEffectType<number | null>
  errorLineField: StateField<DecorationSet>
}

export type LazyEditorView = EditorViewType

let cachedBundlePromise: Promise<CodeMirrorBundle> | null = null

export function loadCodeMirror(): Promise<CodeMirrorBundle> {
  if (cachedBundlePromise) return cachedBundlePromise
  cachedBundlePromise = Promise.all([
    import('@codemirror/state'),
    import('@codemirror/view'),
    import('@codemirror/commands'),
    import('@codemirror/language')
  ]).then(([stateMod, viewMod, cmdMod, langMod]) => {
    const setErrorLineEffect = stateMod.StateEffect.define<number | null>()
    const errorLineDeco = viewMod.Decoration.line({ attributes: { class: 'cm-error-line' } })
    const errorLineField = stateMod.StateField.define<DecorationSet>({
      create() {
        return viewMod.Decoration.none
      },
      update(deco, tr) {
        deco = deco.map(tr.changes)
        for (const e of tr.effects) {
          if (e.is(setErrorLineEffect)) {
            if (e.value === null || e.value < 1 || e.value > tr.state.doc.lines) {
              return viewMod.Decoration.none
            }
            const line = tr.state.doc.line(e.value)
            return viewMod.Decoration.set([errorLineDeco.range(line.from)])
          }
        }
        return deco
      },
      provide: (f) => viewMod.EditorView.decorations.from(f)
    })

    return {
      EditorState: stateMod.EditorState,
      EditorView: viewMod.EditorView,
      lineNumbers: viewMod.lineNumbers,
      keymap: viewMod.keymap,
      Decoration: viewMod.Decoration,
      defaultKeymap: cmdMod.defaultKeymap,
      history: cmdMod.history,
      historyKeymap: cmdMod.historyKeymap,
      syntaxHighlighting: langMod.syntaxHighlighting,
      defaultHighlightStyle: langMod.defaultHighlightStyle,
      setErrorLineEffect,
      errorLineField
    }
  })
  return cachedBundlePromise
}
