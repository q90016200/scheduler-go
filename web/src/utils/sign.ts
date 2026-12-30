import type { SignConfig } from '../types'

export const emptySign = (): SignConfig => ({ secret: '', template: '', algorithm: 'sha256', encoding: 'hex', headers: '{}' })
