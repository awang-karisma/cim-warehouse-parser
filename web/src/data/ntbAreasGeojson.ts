import type * as GeoJSON from 'geojson';
import rawNtbAreas from './ntbAreas.json';
import rawBaliAreas from './baliAreas.json';

export interface NtbAreaProperties {
  name: string;
  code: string;
  type: string;
}

export const NTB_BOUNDS: [[number, number], [number, number]] = [
  [115.75, -9.15],
  [119.38, -8.05],
];

export const REGION_BOUNDS: [[number, number], [number, number]] = [
  [114.43, -9.15],
  [119.38, -8.05],
];

export const NTB_AREA_CENTERS: Record<string, [number, number]> = {
  Mataram: [116.1167, -8.5833],
  'Kota Mataram': [116.1167, -8.5833],
  Ampenan: [116.0772, -8.5736],
  'Lombok Barat': [116.118, -8.695],
  'Lombok Tengah': [116.275, -8.705],
  'Lombok Timur': [116.535, -8.56],
  'Lombok Utara': [116.29, -8.35],
  'Sumbawa Barat': [116.84, -8.75],
  Sumbawa: [117.42, -8.68],
  'Sumbawa Besar': [117.42, -8.49],
  Dompu: [118.46, -8.53],
  Bima: [118.72, -8.58],
  'Kota Bima': [118.7267, -8.46],
  Badung: [115.17, -8.58],
  Bangli: [115.35, -8.36],
  Buleleng: [115.09, -8.17],
  Singaraja: [115.09, -8.11],
  Denpasar: [115.22, -8.67],
  'Kota Denpasar': [115.22, -8.67],
  Gianyar: [115.32, -8.54],
  Jembrana: [114.63, -8.36],
  Negara: [114.62, -8.36],
  Karangasem: [115.61, -8.45],
  Amlapura: [115.61, -8.45],
  Klungkung: [115.40, -8.53],
  Semarapura: [115.40, -8.53],
  Tabanan: [115.12, -8.54],
};
export function normalizeNtbAreaPolygonName(areaName: string): string {
  const cleaned = areaName.trim();
  if (!cleaned) return '';
  const lower = cleaned.toLowerCase();
  if (lower === 'kota mataram' || lower === 'ampenan' || lower === 'mataram') {
    return 'Mataram';
  }
  if (lower === 'sumbawa besar' || lower === 'sumbawa' || lower === 'kabupaten sumbawa' || lower === 'kab. sumbawa') {
    return 'Sumbawa';
  }
  if (lower === 'kabupaten bima' || lower === 'kab. bima' || lower === 'bima') {
    return 'Bima';
  }
  if (lower === 'kota bima') {
    return 'Kota Bima';
  }
  if (lower === 'lombok barat' || lower === 'lobar') {
    return 'Lombok Barat';
  }
  if (lower === 'lombok tengah' || lower === 'loteng') {
    return 'Lombok Tengah';
  }
  if (lower === 'lombok timur' || lower === 'lotim') {
    return 'Lombok Timur';
  }
  if (lower === 'lombok utara' || lower === 'klu') {
    return 'Lombok Utara';
  }
  if (lower === 'sumbawa barat' || lower === 'ksb') {
    return 'Sumbawa Barat';
  }
  if (lower === 'dompu') {
    return 'Dompu';
  }
  if (lower === 'kota denpasar' || lower === 'denpasar') {
    return 'Denpasar';
  }
  if (lower === 'kabupaten badung' || lower === 'kab. badung' || lower === 'badung') {
    return 'Badung';
  }
  if (lower === 'kabupaten bangli' || lower === 'kab. bangli' || lower === 'bangli') {
    return 'Bangli';
  }
  if (lower === 'kabupaten buleleng' || lower === 'kab. buleleng' || lower === 'buleleng' || lower === 'singaraja') {
    return 'Buleleng';
  }
  if (lower === 'kabupaten gianyar' || lower === 'kab. gianyar' || lower === 'gianyar') {
    return 'Gianyar';
  }
  if (lower === 'kabupaten jembrana' || lower === 'kab. jembrana' || lower === 'jembrana' || lower === 'negara') {
    return 'Jembrana';
  }
  if (lower === 'kabupaten karangasem' || lower === 'kab. karangasem' || lower === 'karangasem' || lower === 'amlapura') {
    return 'Karangasem';
  }
  if (lower === 'kabupaten klungkung' || lower === 'kab. klungkung' || lower === 'klungkung' || lower === 'semarapura') {
    return 'Klungkung';
  }
  if (lower === 'kabupaten tabanan' || lower === 'kab. tabanan' || lower === 'tabanan') {
    return 'Tabanan';
  }
  return cleaned;
}

const ntbFeatures = (rawNtbAreas as GeoJSON.FeatureCollection<GeoJSON.Polygon | GeoJSON.MultiPolygon, NtbAreaProperties>).features;
const baliFeatures = (rawBaliAreas as GeoJSON.FeatureCollection<GeoJSON.Polygon | GeoJSON.MultiPolygon, NtbAreaProperties>).features;

export const NTB_AREAS_GEOJSON: GeoJSON.FeatureCollection<
  GeoJSON.Polygon | GeoJSON.MultiPolygon,
  NtbAreaProperties
> = {
  type: 'FeatureCollection',
  features: [...ntbFeatures, ...baliFeatures],
};
