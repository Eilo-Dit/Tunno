import React from 'react'
import { Check, Folder, FolderCog, Pencil, Plus, Trash2, X } from 'lucide-react'
import { getGroupMeta } from '../../utils/format'
import { useI18n } from '../../i18n'
import { Button } from '../ui/button'
import { Input } from '../ui/input'
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '../ui/dialog'

export interface GroupManagerDialogProps {
  open: boolean; onOpenChange: (open: boolean) => void
  existingGroups: string[]; groupCounts: Record<string, number>
  newGroupName: string; setNewGroupName: (v: string) => void
  renamingGroup: string | null; setRenamingGroup: (v: string | null) => void
  renameValue: string; setRenameValue: (v: string) => void
  groupBusy: boolean; onAddGroup: () => void; onRenameGroup: (oldName: string) => void; onDeleteGroup: (name: string) => void
}

export const GroupManagerDialog: React.FC<GroupManagerDialogProps> = ({
  open, onOpenChange, existingGroups, groupCounts, newGroupName, setNewGroupName,
  renamingGroup, setRenamingGroup, renameValue, setRenameValue, groupBusy,
  onAddGroup, onRenameGroup, onDeleteGroup,
}) => {
  const { t } = useI18n()
  return (
    <Dialog open={open} onOpenChange={(v) => { onOpenChange(v); if (!v) setRenamingGroup(null) }}>
      <DialogContent className="max-w-md p-0 overflow-hidden">
        <DialogHeader className="flex-row items-center gap-2 space-y-0">
          <FolderCog className="w-4 h-4 text-muted-foreground" />
          <DialogTitle>{t('connections.groupManage')}</DialogTitle>
        </DialogHeader>
        <div className="p-4 space-y-3">
          <div className="flex gap-1.5">
            <Input autoFocus value={newGroupName} onChange={(e) => setNewGroupName(e.target.value)} onKeyDown={(e) => { if (e.key === 'Enter') onAddGroup() }} placeholder={t('connections.newGroupPlaceholder')} />
            <Button type="button" size="sm" onClick={onAddGroup} disabled={!newGroupName.trim()} className="shrink-0">
              <Plus className="w-3.5 h-3.5" />{t('common.create')}
            </Button>
          </div>
          <div className="max-h-72 overflow-y-auto divide-y divide-border rounded-lg border border-border">
            {existingGroups.length === 0 ? (
              <div className="py-6 text-center text-xs text-muted-foreground">{t('connections.noGroupsHint')}</div>
            ) : existingGroups.map((g) => (
              <div key={g} className="flex items-center justify-between gap-2 px-3 py-2 text-xs">
                {renamingGroup === g ? (
                  <div className="flex-1 flex items-center gap-1.5">
                    <Input
                      autoFocus
                      value={renameValue}
                      onChange={(e) => setRenameValue(e.target.value)}
                      onKeyDown={(e) => { if (e.key === 'Enter') onRenameGroup(g); if (e.key === 'Escape') setRenamingGroup(null) }}
                      className="h-7"
                    />
                    <Button type="button" size="icon" disabled={groupBusy} onClick={() => onRenameGroup(g)} title={t('connections.confirmRename')}><Check className="w-3.5 h-3.5" /></Button>
                    <Button type="button" variant="ghost" size="icon" onClick={() => setRenamingGroup(null)}><X className="w-3.5 h-3.5" /></Button>
                  </div>
                ) : (
                  <>
                    <div className="flex items-center gap-2 min-w-0">
                      <Folder className="w-3.5 h-3.5 text-muted-foreground shrink-0" />
                      <span className="font-medium text-foreground truncate">{getGroupMeta(g).label}</span>
                      <span className="text-[11px] font-mono text-muted-foreground">{groupCounts[g] || 0}</span>
                    </div>
                    <div className="flex items-center gap-0.5 shrink-0">
                      <Button type="button" variant="ghost" size="icon" disabled={groupBusy} onClick={() => { setRenamingGroup(g); setRenameValue(g) }} title={t('connections.renameGroupTitle')}>
                        <Pencil className="w-3.5 h-3.5" />
                      </Button>
                      {g !== '默认' && (
                        <Button type="button" variant="ghost" size="icon" disabled={groupBusy} onClick={() => onDeleteGroup(g)} title={t('connections.deleteGroupTitle')} className="hover:text-destructive hover:bg-destructive/10">
                          <Trash2 className="w-3.5 h-3.5" />
                        </Button>
                      )}
                    </div>
                  </>
                )}
              </div>
            ))}
          </div>
          <p className="text-[11px] text-muted-foreground">{t('connections.groupManageNote')}</p>
        </div>
      </DialogContent>
    </Dialog>
  )
}
