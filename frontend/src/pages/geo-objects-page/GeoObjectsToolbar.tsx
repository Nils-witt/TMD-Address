import { Autocomplete, Button, TextField } from '@mui/material';
import { useTranslation } from 'react-i18next';
import { useGeoObjectGroups } from '../../hooks/useGeoObjects';
import './GeoObjectsToolbar.scss';
import SymbolIcon from '@/components/symbols/SymbolIcon';

export default function GeoObjectsToolbar({
  name,
  group,
  onNameChange,
  onGroupChange,
  selectedCount,
  onCreate,
  onDeleteSelected,
}: {
  name: string;
  group: string;
  onNameChange: (name: string) => void;
  onGroupChange: (group: string) => void;
  selectedCount: number;
  onCreate: () => void;
  onDeleteSelected: () => void;
}) {
  const { t } = useTranslation();
  const groups = useGeoObjectGroups();

  return (
    <div className="geo-objects-toolbar">
      <div className="geo-objects-toolbar__filters">
        <TextField
          label={t('geoObjects.searchLabel')}
          size="small"
          value={name}
          onChange={(e) => onNameChange(e.target.value)}
        />
        <Autocomplete
          options={groups}
          value={group || null}
          onChange={(_, value) => onGroupChange(value ?? '')}
          className="geo-objects-toolbar__select"
          renderInput={(params) => <TextField {...params} label={t('fields.group')} size="small" />}
        />
      </div>
      <div className="geo-objects-toolbar__actions">
        {selectedCount > 0 && (
          <Button
            variant="outlined"
            color="error"
            startIcon={<SymbolIcon name="delete" />}
            onClick={onDeleteSelected}
          >
            {t('geoObjects.deleteSelected', { count: selectedCount })}
          </Button>
        )}
        <Button variant="contained" startIcon={<SymbolIcon name="add" />} onClick={onCreate}>
          {t('geoObjects.newGeoObject')}
        </Button>
      </div>
    </div>
  );
}
