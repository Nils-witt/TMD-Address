import {
  Autocomplete,
  Checkbox,
  Chip,
  FormControl,
  FormControlLabel,
  FormHelperText,
  FormLabel,
  Radio,
  RadioGroup,
  TextField,
} from '@mui/material';
import { isSourceSelectionValid, type SourceSelection } from './sourceSelection';
import './SourceFilterFields.scss';

/** Picks manual rows and collectors. Collector IDs can be typed as well as
 * picked, since only admins can list the collectors, and a file may hold the
 * rows of a collector this server doesn't have. */
export default function SourceFilterFields({
  id,
  value,
  onChange,
  collectorOptions,
  disabled,
  sourceRequired = false,
  hint = 'The streets and house numbers that chosen rows are on come along, whoever owns them.',
}: {
  /** Prefix of the fields' IDs, unique on the page. */
  id: string;
  value: SourceSelection;
  onChange: (value: SourceSelection) => void;
  collectorOptions: string[];
  disabled?: boolean;
  /** Leaves out the choice of all data. */
  sourceRequired?: boolean;
  /** What happens to rows related to the chosen ones. */
  hint?: string;
}) {
  // Where a source is required none is chosen at first, which is no mistake.
  const incomplete = !isSourceSelectionValid(value);
  const invalid = incomplete && !sourceRequired;

  return (
    <FormControl
      className="source-filter-fields"
      disabled={disabled}
      error={invalid}
      {...(sourceRequired && { role: 'group', 'aria-labelledby': `${id}-scope` })}
    >
      <FormLabel id={`${id}-scope`}>Data</FormLabel>
      {!sourceRequired && (
        <RadioGroup
          row
          aria-labelledby={`${id}-scope`}
          value={value.scope}
          onChange={(e) =>
            onChange({ ...value, scope: e.target.value as SourceSelection['scope'] })
          }
        >
          <FormControlLabel value="all" control={<Radio />} label="All data" />
          <FormControlLabel value="selected" control={<Radio />} label="Only from" />
        </RadioGroup>
      )}
      {value.scope === 'selected' && (
        <div className="source-filter-fields__sources">
          <FormControlLabel
            control={
              <Checkbox
                checked={value.manual}
                onChange={(e) => onChange({ ...value, manual: e.target.checked })}
              />
            }
            label="Manual data"
          />
          <Autocomplete
            multiple
            freeSolo
            disabled={disabled}
            options={collectorOptions}
            value={value.collectors}
            onChange={(_, collectors) =>
              onChange({
                ...value,
                collectors: [...new Set(collectors.map((c) => c.trim()).filter(Boolean))],
              })
            }
            renderValue={(selected, getItemProps) =>
              selected.map((option, index) => {
                const { key, ...itemProps } = getItemProps({ index });
                return <Chip key={key} label={option} size="small" {...itemProps} />;
              })
            }
            renderInput={(params) => (
              <TextField
                {...params}
                id={`${id}-collectors`}
                label="Collectors"
                placeholder="Collector ID"
                size="small"
              />
            )}
          />
          <FormHelperText>
            {incomplete ? 'Choose manual data, a collector, or both.' : hint}
          </FormHelperText>
        </div>
      )}
    </FormControl>
  );
}
