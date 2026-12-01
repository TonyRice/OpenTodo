// @vitest-environment happy-dom
// A plain rename is one step of undo history (OpenSpec change undo-rename, #1748): every
// title editor commits through commitTitleEdit (the list's inline editor, the task panel, Triage).
import 'fake-indexeddb/auto'
import { beforeEach, describe, expect, it } from 'vitest'
import { db, useDatabase } from '../lib/db'
import { editPlan, parseEdit } from '../lib/nlp/edit'
import { createProject, createTask, resetDeviceId } from '../lib/ops'
import { createSection } from '../lib/sections'
import { redoBatch, topUndo, undoBatch } from '../lib/undo'
import { commitTitleEdit } from './titleEdit'

let n = 0
beforeEach(() => {
  useDatabase(`title-edit-${Date.now()}-${n++}`)
  resetDeviceId()
})

const rename = async (id: string, title: string) => commitTitleEdit((await db.tasks.get(id))!, { patch: { title }, labels: [], reminders: [] }, [])
const step = async () => topUndo(await db.assistantUndo.toArray())

describe('a plain rename', () => {
  it('records one step named with both titles; undo and redo', async () => {
    const id = await createTask({ title: 'Milk' })
    await rename(id, 'Oat milk')
    expect((await db.tasks.get(id))!.title).toBe('Oat milk')
    const s = await step()
    expect(s?.label).toBe('Renamed “Milk” → “Oat milk”')
    await undoBatch(s!.id)
    expect((await db.tasks.get(id))!.title).toBe('Milk')
    await redoBatch(s!.id)
    expect((await db.tasks.get(id))!.title).toBe('Oat milk')
  })

  it('names a long rename with each title clipped', async () => {
    const id = await createTask({ title: 'a'.repeat(60) })
    await rename(id, 'b'.repeat(60))
    expect((await step())?.label).toBe(`Renamed “${'a'.repeat(49)}…” → “${'b'.repeat(49)}…”`)
    expect((await db.tasks.get(id))!.title).toBe('b'.repeat(60))
  })

  it("the same title records nothing; a repeating task's rename is one step (undo-series-edits)", async () => {
    const id = await createTask({ title: 'Milk' })
    await rename(id, 'Milk')
    expect(await db.assistantUndo.count()).toBe(0)
    const rep = await createTask({ title: 'Take the bins out', due: { date: '2030-01-07' }, recurrence: 'every week' })
    await rename(rep, 'Take the bins and recycling out')
    expect((await db.tasks.get(rep))!.title).toBe('Take the bins and recycling out')
    expect(await db.assistantUndo.count()).toBe(1)
  })
})

describe('a section in an edited title', () => {
  it('moves the task to the section, last, as one undo step', async () => {
    const project = await createProject({ name: 'Home' })
    const section = await createSection(project, 'Backlog')
    const existing = await createTask({ title: 'Already there', project_id: project, section_id: section })
    const id = await createTask({ title: 'File the receipts', project_id: project })
    const task = (await db.tasks.get(id))!
    const plan = editPlan(task, parseEdit(task.title, `${task.title} /Backlog`, {
      today: '2026-10-09', languages: ['en'], projects: [{ id: project, name: 'Home' }], projectId: project,
      sections: [{ id: section, name: 'Backlog', project_id: project }],
    }))
    await commitTitleEdit(task, plan, [])
    const after = (await db.tasks.get(id))!
    expect(after).toMatchObject({ title: 'File the receipts', project_id: project, section_id: section })
    expect(after.position).toBeGreaterThan((await db.tasks.get(existing))!.position)
    const undoStep = await step()
    expect(undoStep).toBeTruthy()
    await undoBatch(undoStep!.id)
    expect((await db.tasks.get(id))!.section_id).toBeNull()
  })

  it("moves a task to another project's section", async () => {
    const home = await createProject({ name: 'Home' })
    const work = await createProject({ name: 'Work' })
    const section = await createSection(work, 'Doing')
    const id = await createTask({ title: 'File the receipts', project_id: home })
    const task = (await db.tasks.get(id))!
    const plan = editPlan(task, parseEdit(task.title, `${task.title} /Work/Doing`, {
      today: '2026-10-09', languages: ['en'], projects: [{ id: home, name: 'Home' }, { id: work, name: 'Work' }],
      sections: [{ id: section, name: 'Doing', project_id: work }],
    }))
    await commitTitleEdit(task, plan, [], (projectId) => (projectId === work ? 'Work' : 'Home'))
    expect((await db.tasks.get(id))!).toMatchObject({ project_id: work, section_id: section })
  })

  it('a recurring task carries the section', async () => {
    const project = await createProject({ name: 'Home' })
    const section = await createSection(project, 'Backlog')
    const id = await createTask({ title: 'Water plants', project_id: project, due: { date: '2030-01-07' }, recurrence: 'every week' })
    const task = (await db.tasks.get(id))!
    const plan = editPlan(task, parseEdit(task.title, `${task.title} /Backlog`, {
      today: '2026-10-09', languages: ['en'], projects: [{ id: project, name: 'Home' }], projectId: project,
      sections: [{ id: section, name: 'Backlog', project_id: project }],
    }))
    await commitTitleEdit(task, plan, [])
    expect((await db.tasks.get(id))!.section_id).toBe(section)
  })
})
