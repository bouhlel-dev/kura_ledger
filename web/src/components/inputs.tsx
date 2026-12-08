// Thin React wrappers around Material Web's form controls.
//
// These elements hold their value as a property and emit plain DOM events, so
// each wrapper mirrors the value into the element with a ref effect and listens
// for input/change directly, rather than relying on React's synthetic events.

import { useEffect, useRef, type ReactNode } from 'react';

import { CURRENCY_CODES, lookupCurrency } from '../money/currencies';
import type { MdCheckboxElement, MdSelectElement, MdTextFieldElement } from './elements';

// ------------------------------------------------------------------ text field

export interface TextFieldProps {
  label: string;
  value: string;
  onValueChange: (value: string) => void;
  type?: string;
  placeholder?: string;
  supportingText?: string;
  errorText?: string;
  error?: boolean;
  required?: boolean;
  disabled?: boolean;
  prefixText?: string;
  inputMode?: string;
  /** Filled into the element's leading-icon slot. */
  leadingIcon?: ReactNode;
  /** Filled into the element's trailing-icon slot. */
  trailingIcon?: ReactNode;
  /** Focus the field when its dialog opens. */
  autofocus?: boolean;
  onEnter?: () => void;
  className?: string;
}

export function TextField({
  label,
  value,
  onValueChange,
  type = 'text',
  placeholder,
  supportingText,
  errorText,
  error,
  required,
  disabled,
  prefixText,
  inputMode,
  leadingIcon,
  trailingIcon,
  autofocus,
  onEnter,
  className,
}: TextFieldProps) {
  const ref = useRef<MdTextFieldElement>(null);
  const changeRef = useRef(onValueChange);
  const enterRef = useRef(onEnter);
  changeRef.current = onValueChange;
  enterRef.current = onEnter;

  useEffect(() => {
    const el = ref.current;
    if (el && el.value !== value) el.value = value;
  }, [value]);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const onInput = () => changeRef.current(el.value);
    const onKeydown = (event: KeyboardEvent) => {
      if (event.key === 'Enter') enterRef.current?.();
    };
    el.addEventListener('input', onInput);
    el.addEventListener('keydown', onKeydown);
    return () => {
      el.removeEventListener('input', onInput);
      el.removeEventListener('keydown', onKeydown);
    };
  }, []);

  return (
    <md-outlined-text-field
      ref={ref}
      className={className}
      label={label}
      type={type}
      placeholder={placeholder}
      supporting-text={supportingText}
      error-text={errorText}
      prefix-text={prefixText}
      error={error}
      required={required}
      disabled={disabled}
      inputmode={inputMode}
      autofocus={autofocus}
    >
      {leadingIcon ? <span slot="leading-icon">{leadingIcon}</span> : null}
      {trailingIcon ? <span slot="trailing-icon">{trailingIcon}</span> : null}
    </md-outlined-text-field>
  );
}

// ---------------------------------------------------------------------- select

export interface SelectOption {
  value: string;
  label: string;
}

export function Select({
  label,
  value,
  options,
  onValueChange,
  required,
  disabled,
  supportingText,
  error,
  errorText,
  className,
}: {
  label: string;
  value: string;
  options: SelectOption[];
  onValueChange: (value: string) => void;
  required?: boolean;
  disabled?: boolean;
  supportingText?: string;
  error?: boolean;
  errorText?: string;
  className?: string;
}) {
  const ref = useRef<MdSelectElement>(null);
  const changeRef = useRef(onValueChange);
  changeRef.current = onValueChange;

  useEffect(() => {
    const el = ref.current;
    // Always assign (even when the value is unchanged) so the select picks the
    // matching option. Skipping the no-op case leaves an empty-string value
    // unselected, which renders a blank field for "All" style options.
    if (el) el.value = value;
  }, [value]);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const onChange = () => changeRef.current(el.value);
    el.addEventListener('change', onChange);
    return () => el.removeEventListener('change', onChange);
  }, []);

  return (
    <md-outlined-select
      ref={ref}
      className={className}
      label={label}
      required={required}
      disabled={disabled}
      supporting-text={supportingText}
      error-text={errorText}
      error={error}
    >
      {options.map((option) => (
        <md-select-option key={option.value} value={option.value} selected={option.value === value}>
          <span slot="headline">{option.label}</span>
        </md-select-option>
      ))}
    </md-outlined-select>
  );
}

/** The currency picker options, in a stable order. */
export const CURRENCY_OPTIONS: SelectOption[] = CURRENCY_CODES.map((code) => ({
  value: code,
  label: `${code} — ${lookupCurrency(code).symbol || code}`,
}));

// ------------------------------------------------------------------- checkbox

export function Checkbox({
  label,
  checked,
  onCheckedChange,
  supportingText,
  className,
}: {
  label: string;
  checked: boolean;
  onCheckedChange: (checked: boolean) => void;
  supportingText?: string;
  className?: string;
}) {
  const ref = useRef<MdCheckboxElement>(null);
  const changeRef = useRef(onCheckedChange);
  changeRef.current = onCheckedChange;

  useEffect(() => {
    const el = ref.current;
    if (el && el.checked !== checked) el.checked = checked;
  }, [checked]);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const onChange = () => changeRef.current(el.checked);
    el.addEventListener('change', onChange);
    return () => el.removeEventListener('change', onChange);
  }, []);

  return (
    <label className={`kura-checkbox${className ? ` ${className}` : ''}`}>
      <md-checkbox ref={ref} checked={checked} />
      <span className="kura-checkbox__text">
        <span className="md-typescale-body-medium">{label}</span>
        {supportingText ? <span className="kura-checkbox__hint md-typescale-body-small">{supportingText}</span> : null}
      </span>
    </label>
  );
}

// ----------------------------------------------------------------- money input

/**
 * AmountField pairs a currency picker with a free-text amount. The typed value
 * stays in major units (what the user sees); the caller converts it to minor
 * units with parseMinor at submit time.
 */
export function AmountField({
  amount,
  onAmountChange,
  currency,
  onCurrencyChange,
  amountLabel,
  currencyLabel,
  error,
  errorText,
  supportingText,
  header,
}: {
  amount: string;
  onAmountChange: (value: string) => void;
  currency: string;
  onCurrencyChange: (value: string) => void;
  amountLabel: string;
  currencyLabel: string;
  error?: boolean;
  errorText?: string;
  supportingText?: string;
  header?: ReactNode;
}) {
  return (
    <div className="kura-amount-field">
      {header}
      <div className="kura-amount-field__row">
        <TextField
          label={amountLabel}
          value={amount}
          onValueChange={onAmountChange}
          type="text"
          error={error}
          errorText={errorText}
          supportingText={supportingText}
          autofocus
          className="kura-amount-field__amount"
        />
        <Select
          label={currencyLabel}
          value={currency}
          options={CURRENCY_OPTIONS}
          onValueChange={onCurrencyChange}
          className="kura-amount-field__currency"
        />
      </div>
    </div>
  );
}
