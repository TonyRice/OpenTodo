import { describe, expect, it } from 'vitest'
import { matchSection, sectionMiss, type ProjectRef, type SectionRef } from './attributes'
import { parse, type ParseContext } from './parse'

const PROJECTS: ProjectRef[] = [
  { id: 'p-home', name: 'Home' },
  { id: 'p-work', name: 'Work' },
  { id: 'p-docs', name: 'Docs', parent_id: 'p-home' },
  { id: 'p-old', name: 'Oldies', archived: true },
  { id: 'p-gone', name: 'Garden', deleted_at: 5 },
]

const SECTIONS: SectionRef[] = [
  { id: 's-home-backlog', name: 'Backlog', project_id: 'p-home', position: 1 },
  { id: 's-home-archive', name: 'Backlog archive', project_id: 'p-home', position: 2 },
  { id: 's-work-backlog', name: 'Backlog', project_id: 'p-work', position: 1 },
  { id: 's-docs-backlog', name: 'Backlog', project_id: 'p-docs', position: 1 },
  { id: 's-home-progress', name: 'In progress', project_id: 'p-home', position: 3 },
  { id: 's-old', name: 'Backlog', project_id: 'p-old' },
  { id: 's-deleted', name: 'Backlog', project_id: 'p-home', deleted_at: 5 },
  { id: 's-missing', name: 'Backlog', project_id: 'p-nowhere' },
]

const ctx = (over: Partial<ParseContext> = {}): ParseContext => ({
  today: '2026-10-09', now: '10:00', languages: ['en'], projects: PROJECTS, sections: SECTIONS, ...over,
})

describe('matchSection', () => {
  it('resolves a bare section in the field project first', () => {
    expect(matchSection('/Backlog', SECTIONS, PROJECTS, 'p-home')?.id).toBe('s-home-backlog')
    expect(matchSection('/Backlog', SECTIONS, PROJECTS, 'p-work')?.id).toBe('s-work-backlog')
  })

  it('does not fall back to another project when the field has one', () => {
    expect(matchSection('/Backlog', SECTIONS, PROJECTS, 'p-gone')).toBeNull()
  })

  it('resolves a unique section elsewhere only without a project', () => {
    expect(matchSection('/Inprogress', SECTIONS, PROJECTS)?.id).toBe('s-home-progress')
    expect(matchSection('/Backlog', SECTIONS, PROJECTS)).toBeNull()
  })

  it('resolves a qualified project, including a nested project path', () => {
    expect(matchSection('/Work/Backlog', SECTIONS, PROJECTS)?.id).toBe('s-work-backlog')
    expect(matchSection('/Home/Docs/Backlog', SECTIONS, PROJECTS)?.id).toBe('s-docs-backlog')
    expect(matchSection('/Home/Backlog', SECTIONS, PROJECTS)?.id).toBe('s-home-backlog')
  })

  it('ignores sections of archived or deleted projects, deleted sections and unsynced projects', () => {
    expect(matchSection('/Oldies/Backlog', SECTIONS, PROJECTS)).toBeNull()
    expect(matchSection('/Garden/Backlog', SECTIONS, PROJECTS)).toBeNull()
    expect(matchSection('/Home/Del', SECTIONS, PROJECTS, 'p-home')).toBeNull()
    expect(matchSection('/Not synced/Backlog', SECTIONS, PROJECTS)).toBeNull()
  })

  it('prefers an exact name over a longer prefix and is deterministic on duplicates', () => {
    expect(matchSection('/Backlog', SECTIONS, PROJECTS, 'p-home')?.id).toBe('s-home-backlog')
    const duplicates: SectionRef[] = [
      { id: 'z', name: 'Doing', project_id: 'p-home', position: 2 },
      { id: 'a', name: 'Doing', project_id: 'p-home', position: 1 },
    ]
    expect(matchSection('/Doing', duplicates, PROJECTS, 'p-home')?.id).toBe('a')
  })

  it('leaves ordinary paths and a lone slash as text', () => {
    expect(matchSection('/usr/local/bin', SECTIONS, PROJECTS)).toBeNull()
    expect(matchSection('/', SECTIONS, PROJECTS)).toBeNull()
    expect(matchSection('/Backlog/', SECTIONS, PROJECTS)).toBeNull()
  })
})

describe('sectionMiss', () => {
  it('reports no match and an ambiguous prefix', () => {
    expect(sectionMiss('/Done', SECTIONS, PROJECTS, 'p-home')).toEqual({ reason: 'none' })
    expect(sectionMiss('/Back', SECTIONS, PROJECTS, 'p-home')).toEqual({ reason: 'ambiguous', count: 2 })
  })

  it('is silent for a multi-segment path whose project does not resolve', () => {
    expect(sectionMiss('/usr/local/bin', SECTIONS, PROJECTS)).toBeNull()
  })

  it('reports a qualified miss when the project resolves', () => {
    expect(sectionMiss('/Work/Done', SECTIONS, PROJECTS)).toEqual({ reason: 'none' })
  })
})

describe('parse: section tokens', () => {
  it('sets the section and its project, with both chips for one token', () => {
    const r = parse('File the receipts /Backlog', ctx({ projectId: 'p-home' }))
    expect(r).toMatchObject({ title: 'File the receipts', projectId: 'p-home', sectionId: 's-home-backlog' })
    expect(r.chips.filter((c) => c.kind === 'section' || c.kind === 'project').map((c) => [c.kind, c.spans[0].text]))
      .toEqual([['section', '/Backlog'], ['project', '/Backlog']])
  })

  it('lets a project token anywhere scope an earlier bare section', () => {
    const r = parse('File /Backlog #Work', ctx())
    expect(r).toMatchObject({ title: 'File', projectId: 'p-work', sectionId: 's-work-backlog' })
  })

  it('does not guess another project when the field has one', () => {
    const r = parse('File /Backlog', ctx({ projectId: 'p-work', sections: [SECTIONS[0]] }))
    expect(r).toMatchObject({ title: 'File /Backlog', projectId: null, sectionId: null })
    expect(r.unmatched).toEqual([expect.objectContaining({ kind: 'section', reason: 'none' })])
  })

  it('keeps a quoted token as text', () => {
    expect(parse('Review "/Backlog"', ctx({ projectId: 'p-home' }))).toMatchObject({ title: 'Review /Backlog', sectionId: null })
  })

  it('leaves the token as text when no section data is supplied', () => {
    expect(parse('File /Backlog', ctx({ sections: undefined }))).toMatchObject({ title: 'File /Backlog', sectionId: null, unmatched: [] })
  })

  it('stops at the first section token', () => {
    const r = parse('File /Backlog /Inprogress', ctx({ projectId: 'p-home' }))
    expect(r).toMatchObject({ title: 'File /Inprogress', sectionId: 's-home-backlog' })
  })
})
