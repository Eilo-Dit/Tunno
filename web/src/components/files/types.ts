import type { FileEntry } from '../../types/api'

export type SortField = 'name' | 'size' | 'mod_time'

export interface FileEditorState {
  path: string
  content: string
  original: string
  size: number
  loading: boolean
  saving: boolean
  tooLarge?: boolean
}

export interface PromptModalState {
  kind: 'mkdir' | 'newfile' | 'rename' | 'chmod'
  title: string
  label: string
  value: string
  entry?: FileEntry
}

export interface FileContextMenuState {
  x: number
  y: number
  entry: FileEntry
}
