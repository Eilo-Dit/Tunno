import React from 'react'
import { Terminal, FolderSync, Database, Flame, Layers, HardDrive, FileCode2 } from 'lucide-react'
import type { ConnectionType } from '../types/api'

const ICONS: Record<string, React.ComponentType<{ className?: string }>> = {
  ssh: Terminal, ftp: FolderSync, clickhouse: Flame, mysql: Database, postgres: HardDrive, sqlite: FileCode2, redis: Layers,
}

export const ConnectionIcon: React.FC<{ type: ConnectionType | string; className?: string }> = ({
  type, className = 'w-4 h-4',
}) => {
  const Icon = ICONS[type] || Database
  return <Icon className={className} />
}
