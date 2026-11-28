import { useEffect, useRef, useState, type FormEvent } from 'react'
import { toast } from 'sonner'
import { ApiError } from '../api/client'
import { useCreateGeofence, useDeleteGeofence, useGeofences } from '../api/hooks'
import { CATEGORIES, type Category } from '../api/types'
import { CATEGORY_LABEL, formatRelative } from '../lib/format'
import { closeRing, formatCoordinates, openRing, parseCoordinates, uniqueVertexCount } from '../lib/geo'
import { useWorkspace } from '../workspace'
import { Button, CategoryBadge, EmptyState, ErrorNotice, Field, Section, Spinner } from './ui'

function CreateGeofenceForm() {
  const { mapMode, setMapMode, draftPoints, setDraftPoints, focusGeofence } = useWorkspace()
  const create = useCreateGeofence()
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const [category, setCategory] = useState<Category>('delivery_zone')
  const [coordsText, setCoordsText] = useState('')
  const [coordsError, setCoordsError] = useState<string>()
  const [errors, setErrors] = useState<{ name?: string; coordinates?: string; form?: string }>({})

  // Map clicks update the draft; mirror them into the text box (but don't
  // reformat what the user is typing).
  const editingText = useRef(false)
  useEffect(() => {
    if (editingText.current) {
      editingText.current = false
      return
    }
    if (mapMode === 'draw') {
      setCoordsText(formatCoordinates(draftPoints.length >= 3 ? closeRing(draftPoints) : draftPoints))
      setCoordsError(undefined)
    }
  }, [draftPoints, mapMode])

  const onCoordsChange = (text: string) => {
    setCoordsText(text)
    const parsed = parseCoordinates(text)
    if (parsed.ok) {
      setCoordsError(undefined)
      editingText.current = true
      setDraftPoints(openRing(parsed.points))
    } else {
      setCoordsError(parsed.error)
    }
  }

  const reset = () => {
    setName('')
    setDescription('')
    setCoordsText('')
    setDraftPoints([])
    setErrors({})
    setCoordsError(undefined)
    if (mapMode === 'draw') setMapMode('idle')
  }

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault()
    const next: typeof errors = {}
    if (!name.trim()) next.name = 'Give the geofence a name.'
    const parsed = parseCoordinates(coordsText)
    if (!parsed.ok) next.coordinates = parsed.error
    else if (uniqueVertexCount(parsed.points) < 3) next.coordinates = 'A geofence needs at least 3 distinct corners.'
    setErrors(next)
    if (Object.keys(next).length > 0 || !parsed.ok) return

    // The API requires a closed ring; close it for the user if needed.
    const coordinates = closeRing(parsed.points)
    try {
      const res = await create.mutateAsync({ name: name.trim(), description: description.trim(), category, coordinates })
      toast.success(`Geofence “${res.name}” created`)
      reset()
      focusGeofence(res.id)
    } catch (err) {
      const apiErr = err as ApiError
      if (apiErr.field === 'name' || apiErr.field === 'coordinates') setErrors({ [apiErr.field]: apiErr.message })
      else setErrors({ form: apiErr.message })
    }
  }

  const drawing = mapMode === 'draw'

  return (
    <form className="form" onSubmit={onSubmit} noValidate>
      <Field label="Name" htmlFor="gf-name" error={errors.name}>
        <input id="gf-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="Downtown Delivery Zone" maxLength={200} />
      </Field>
      <Field label="Description (optional)" htmlFor="gf-desc">
        <input id="gf-desc" value={description} onChange={(e) => setDescription(e.target.value)} placeholder="Main delivery area" maxLength={2000} />
      </Field>
      <Field label="Category" htmlFor="gf-cat">
        <select id="gf-cat" value={category} onChange={(e) => setCategory(e.target.value as Category)}>
          {CATEGORIES.map((c) => (
            <option key={c} value={c}>
              {CATEGORY_LABEL[c]}
            </option>
          ))}
        </select>
      </Field>
      <Field
        label="Boundary"
        htmlFor="gf-coords"
        error={errors.coordinates ?? coordsError}
        hint={
          <>
            Draw on the map, or paste <code>[[lat, lng], …]</code> / one <code>lat, lng</code> per line. The polygon is
            closed automatically.
          </>
        }
      >
        <div className="row">
          <Button
            variant={drawing ? 'primary' : 'secondary'}
            size="sm"
            onClick={() => {
              if (!drawing) setDraftPoints([])
              setMapMode(drawing ? 'idle' : 'draw')
            }}
          >
            {drawing ? 'Stop drawing' : 'Draw on map'}
          </Button>
          {draftPoints.length > 0 && (
            <Button size="sm" variant="ghost" onClick={() => onCoordsChange('')}>
              Clear points
            </Button>
          )}
        </div>
        <textarea
          id="gf-coords"
          rows={6}
          value={coordsText}
          onChange={(e) => onCoordsChange(e.target.value)}
          placeholder={'[\n  [37.7749, -122.4194],\n  [37.7849, -122.4194],\n  [37.7849, -122.4094]\n]'}
          spellCheck={false}
          className="mono"
        />
      </Field>
      {errors.form && <ErrorNotice error={new Error(errors.form)} />}
      <div className="row row-end">
        <Button variant="ghost" onClick={reset} disabled={create.isPending}>
          Reset
        </Button>
        <Button type="submit" variant="primary" loading={create.isPending}>
          Create geofence
        </Button>
      </div>
    </form>
  )
}

function GeofenceList() {
  const [category, setCategory] = useState<Category | ''>('')
  const geofences = useGeofences(category)
  const remove = useDeleteGeofence()
  const { focusGeofence } = useWorkspace()

  const onDelete = async (id: string, name: string) => {
    if (!window.confirm(`Delete “${name}”? Its alert rules and event history will be deleted too.`)) return
    try {
      await remove.mutateAsync(id)
      toast.success(`Deleted “${name}”`)
    } catch (err) {
      toast.error('Could not delete geofence', { description: (err as Error).message })
    }
  }

  const list = geofences.data?.geofences ?? []

  return (
    <Section
      title={`Geofences${geofences.data ? ` (${geofences.data.total_count})` : ''}`}
      actions={geofences.isFetching && !geofences.isLoading ? <Spinner /> : null}
    >
      <div className="chips" role="group" aria-label="Filter by category">
        {(['', ...CATEGORIES] as const).map((c) => (
          <button key={c || 'all'} type="button" className={`chip ${category === c ? 'chip-on' : ''}`} onClick={() => setCategory(c)}>
            {c ? CATEGORY_LABEL[c] : 'All'}
          </button>
        ))}
      </div>
      {geofences.isLoading ? (
        <Spinner label="Loading geofences…" />
      ) : geofences.error ? (
        <ErrorNotice error={geofences.error} onRetry={() => geofences.refetch()} />
      ) : list.length === 0 ? (
        <EmptyState title={category ? `No ${CATEGORY_LABEL[category].toLowerCase()}s yet` : 'No geofences yet'}>
          Create one above by drawing on the map.
        </EmptyState>
      ) : (
        <ul className="list">
          {list.map((g) => (
            <li key={g.id} className="list-item">
              <button type="button" className="list-main" onClick={() => focusGeofence(g.id)} title="Show on map">
                <span className="list-title">{g.name}</span>
                <span className="list-meta">
                  <CategoryBadge category={g.category} />
                  <span>{g.coordinates.length - 1} corners</span>
                  <span>created {formatRelative(g.created_at)}</span>
                </span>
                {g.description && <span className="list-desc">{g.description}</span>}
                <span className="list-id">{g.id}</span>
              </button>
              <Button size="sm" variant="ghost" aria-label={`Delete ${g.name}`} onClick={() => onDelete(g.id, g.name)}>
                Delete
              </Button>
            </li>
          ))}
        </ul>
      )}
    </Section>
  )
}

export function GeofencePanel() {
  return (
    <>
      <Section title="New geofence">
        <CreateGeofenceForm />
      </Section>
      <GeofenceList />
    </>
  )
}
