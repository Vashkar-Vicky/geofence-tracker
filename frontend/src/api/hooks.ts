// React Query hooks: one place for cache keys, fetching and invalidation.
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { request } from './client'
import type {
  AlertHistory,
  AlertRuleList,
  Category,
  ConfigureAlertRequest,
  CreateGeofenceRequest,
  CreateGeofenceResponse,
  CreateVehicleRequest,
  CreateVehicleResponse,
  GeofenceList,
  LocationUpdateRequest,
  LocationUpdateResponse,
  VehicleList,
  VehicleLocationStatus,
  ViolationFilters,
  ViolationList,
} from './types'

export const queryKeys = {
  geofences: (category?: Category | '') => ['geofences', category ?? ''] as const,
  vehicles: ['vehicles'] as const,
  vehicleLocation: (id: string) => ['vehicle-location', id] as const,
  alertRules: (geofenceId = '', vehicleId = '') => ['alert-rules', geofenceId, vehicleId] as const,
  violations: (filters: ViolationFilters) => ['violations', filters] as const,
  alertHistory: ['alert-history'] as const,
}

const MAX_LIST = 1000

export function useGeofences(category: Category | '' = '') {
  return useQuery({
    queryKey: queryKeys.geofences(category),
    queryFn: () => request<GeofenceList>('GET', '/geofences', { query: { category, limit: MAX_LIST } }),
    placeholderData: keepPreviousData,
  })
}

export function useVehicles() {
  return useQuery({
    queryKey: queryKeys.vehicles,
    queryFn: () => request<VehicleList>('GET', '/vehicles', { query: { limit: MAX_LIST } }),
    // Positions can change from other clients (e.g. a simulator), so keep the map fresh.
    refetchInterval: 15_000,
  })
}

export function useVehicleLocation(vehicleId: string | null) {
  return useQuery({
    queryKey: queryKeys.vehicleLocation(vehicleId ?? ''),
    queryFn: () => request<VehicleLocationStatus>('GET', `/vehicles/location/${encodeURIComponent(vehicleId!)}`),
    enabled: !!vehicleId,
  })
}

export function useAlertRules(geofenceId = '', vehicleId = '') {
  return useQuery({
    queryKey: queryKeys.alertRules(geofenceId, vehicleId),
    queryFn: () =>
      request<AlertRuleList>('GET', '/alerts', { query: { geofence_id: geofenceId, vehicle_id: vehicleId, limit: MAX_LIST } }),
    placeholderData: keepPreviousData,
  })
}

export function useViolations(filters: ViolationFilters) {
  return useQuery({
    queryKey: queryKeys.violations(filters),
    queryFn: () => request<ViolationList>('GET', '/violations/history', { query: { ...filters } }),
    placeholderData: keepPreviousData,
  })
}

export function useAlertHistory() {
  return useQuery({
    queryKey: queryKeys.alertHistory,
    queryFn: () => request<AlertHistory>('GET', '/alerts/history', { query: { limit: 50 } }),
    staleTime: Infinity, // the WebSocket keeps the feed current after the initial backfill
  })
}

export function useCreateGeofence() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: CreateGeofenceRequest) => request<CreateGeofenceResponse>('POST', '/geofences', { body }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['geofences'] }),
  })
}

export function useDeleteGeofence() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => request('DELETE', `/geofences/${encodeURIComponent(id)}`),
    onSuccess: () => {
      for (const key of ['geofences', 'alert-rules', 'violations', 'vehicle-location']) {
        qc.invalidateQueries({ queryKey: [key] })
      }
    },
  })
}

export function useCreateVehicle() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: CreateVehicleRequest) => request<CreateVehicleResponse>('POST', '/vehicles', { body }),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.vehicles }),
  })
}

export function useUpdateLocation() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: LocationUpdateRequest) => request<LocationUpdateResponse>('POST', '/vehicles/location', { body }),
    onSuccess: (_data, vars) => {
      qc.invalidateQueries({ queryKey: queryKeys.vehicles })
      qc.invalidateQueries({ queryKey: queryKeys.vehicleLocation(vars.vehicle_id) })
      qc.invalidateQueries({ queryKey: ['violations'] })
    },
  })
}

export function useConfigureAlert() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: ConfigureAlertRequest) => request('POST', '/alerts/configure', { body }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['alert-rules'] }),
  })
}

export function useSetAlertRuleStatus() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, status }: { id: string; status: 'active' | 'inactive' }) =>
      request('PATCH', `/alerts/${encodeURIComponent(id)}`, { body: { status } }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['alert-rules'] }),
  })
}

export function useDeleteAlertRule() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => request('DELETE', `/alerts/${encodeURIComponent(id)}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['alert-rules'] }),
  })
}
