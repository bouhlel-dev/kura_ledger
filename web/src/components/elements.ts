// Registers the Material Web components the dashboard uses and teaches
// TypeScript about the <md-*> tags.
//
// Only the elements Kura actually renders are imported, so the bundle carries
// no dead components. Every import has the side effect of defining a custom
// element; the JSX augmentation below is what makes the tags type-check.

import '@material/web/button/filled-button.js';
import '@material/web/button/outlined-button.js';
import '@material/web/button/text-button.js';
import '@material/web/button/elevated-button.js';
import '@material/web/button/filled-tonal-button.js';
import '@material/web/iconbutton/icon-button.js';
import '@material/web/icon/icon.js';
import '@material/web/textfield/outlined-text-field.js';
import '@material/web/textfield/filled-text-field.js';
import '@material/web/chips/assist-chip.js';
import '@material/web/chips/filter-chip.js';
import '@material/web/chips/input-chip.js';
import '@material/web/checkbox/checkbox.js';
import '@material/web/dialog/dialog.js';
import '@material/web/menu/menu.js';
import '@material/web/menu/menu-item.js';
import '@material/web/select/outlined-select.js';
import '@material/web/select/select-option.js';
import '@material/web/progress/linear-progress.js';
import '@material/web/progress/circular-progress.js';
import '@material/web/fab/fab.js';
import '@material/web/divider/divider.js';
import '@material/web/elevation/elevation.js';
import '@material/web/labs/segmentedbuttonset/outlined-segmented-button-set.js';
import '@material/web/labs/segmentedbutton/outlined-segmented-button.js';

import type * as React from 'react';

/** Common props shared by every Material Web element. */
type MdBase = React.DetailedHTMLProps<React.HTMLAttributes<HTMLElement>, HTMLElement>;

interface ButtonProps extends MdBase {
  disabled?: boolean;
  type?: 'submit' | 'button' | 'reset';
  href?: string;
  target?: string;
  'trailing-icon'?: boolean;
}

interface TextFieldProps extends MdBase {
  label?: string;
  value?: string;
  type?: string;
  autofocus?: boolean;
  name?: string;
  placeholder?: string;
  'supporting-text'?: string;
  'error-text'?: string;
  'prefix-text'?: string;
  'suffix-text'?: string;
  error?: boolean;
  required?: boolean;
  disabled?: boolean;
  readonly?: boolean;
  autocomplete?: string;
  inputmode?: string;
  pattern?: string;
  min?: string;
  max?: string;
  step?: string;
  maxlength?: number;
  minlength?: number;
  rows?: number;
  quick?: boolean;
}

interface ChipProps extends MdBase {
  label?: string;
  elevated?: boolean;
  selected?: boolean;
  disabled?: boolean;
  removable?: boolean;
  href?: string;
  target?: string;
}

interface SegmentedButtonProps extends MdBase {
  label?: string;
  value?: string;
  selected?: boolean;
  disabled?: boolean;
  'no-checkmark'?: boolean;
}

interface SegmentedButtonSetProps extends MdBase {
  value?: string;
  multiselect?: boolean;
  required?: boolean;
  disabled?: boolean;
}

interface IconButtonProps extends MdBase {
  type?: 'submit' | 'button' | 'reset';
  selected?: boolean;
  toggle?: boolean;
  disabled?: boolean;
  href?: string;
  target?: string;
}

interface DialogProps extends MdBase {
  open?: boolean;
  type?: 'alert' | 'dialog';
  'no-focus-trap'?: boolean;
  'quick'?: boolean;
}

interface MenuProps extends MdBase {
  open?: boolean;
  quick?: boolean;
  positioning?: string;
  anchor?: string;
}

interface MenuItemProps extends MdBase {
  disabled?: boolean;
  type?: 'menuitem' | 'option';
  'typeahead-text'?: string;
  selected?: boolean;
  href?: string;
}

interface SelectProps extends MdBase {
  label?: string;
  value?: string;
  name?: string;
  required?: boolean;
  disabled?: boolean;
  error?: boolean;
  'error-text'?: string;
  'supporting-text'?: string;
  quick?: boolean;
}

interface SelectOptionProps extends MdBase {
  value?: string;
  selected?: boolean;
  disabled?: boolean;
  type?: 'menuitem' | 'option';
}

interface LinearProgressProps extends MdBase {
  indeterminate?: boolean;
  value?: number;
  max?: number;
  buffer?: number;
}

interface CircularProgressProps extends MdBase {
  indeterminate?: boolean;
  value?: number;
  max?: number;
}

interface FabProps extends MdBase {
  label?: string;
  size?: 'small' | 'medium' | 'large';
  lowered?: boolean;
  disabled?: boolean;
  variant?: 'surface' | 'primary' | 'secondary' | 'tertiary';
}

interface CheckboxProps extends MdBase {
  checked?: boolean;
  indeterminate?: boolean;
  disabled?: boolean;
  required?: boolean;
  value?: string;
  name?: string;
}

interface DividerProps extends MdBase {
  inset?: boolean;
  'inset-start'?: boolean;
  'inset-end'?: boolean;
}

interface ElevationProps extends MdBase {
  level?: number;
}

declare module 'react' {
  namespace JSX {
    interface IntrinsicElements {
      'md-filled-button': ButtonProps;
      'md-outlined-button': ButtonProps;
      'md-text-button': ButtonProps;
      'md-elevated-button': ButtonProps;
      'md-filled-tonal-button': ButtonProps;
      'md-icon-button': IconButtonProps;
      'md-icon': MdBase & { filled?: boolean; weight?: number; grade?: number };
      'md-outlined-text-field': TextFieldProps;
      'md-filled-text-field': TextFieldProps;
      'md-assist-chip': ChipProps;
      'md-filter-chip': ChipProps;
      'md-input-chip': ChipProps;
      'md-checkbox': CheckboxProps;
      'md-dialog': DialogProps;
      'md-menu': MenuProps;
      'md-menu-item': MenuItemProps;
      'md-outlined-select': SelectProps;
      'md-select-option': SelectOptionProps;
      'md-linear-progress': LinearProgressProps;
      'md-circular-progress': CircularProgressProps;
      'md-fab': FabProps;
      'md-divider': DividerProps;
      'md-elevation': ElevationProps;
      'md-outlined-segmented-button-set': SegmentedButtonSetProps;
      'md-outlined-segmented-button': SegmentedButtonProps;
    }
  }
}

/** The imperative surface of md-dialog. */
export interface MdDialogElement extends HTMLElement {
  open: boolean;
  returnValue: string;
  show(): Promise<void>;
  close(returnValue?: string): Promise<void>;
}

/** The value-bearing surface of md-outlined-select. */
export interface MdSelectElement extends HTMLElement {
  value: string;
  selectedIndex: number;
  select(value: string): void;
  selectIndex(index: number): void;
}

/** The imperative surface of md-menu. */
export interface MdMenuElement extends HTMLElement {
  open: boolean;
  anchorElement: HTMLElement | null;
  show(): void;
  close(): void;
}

/** The value-bearing surface of md-outlined-text-field. */
export interface MdTextFieldElement extends HTMLElement {
  value: string;
  error: boolean;
  select(): void;
}

/** The value-bearing surface of md-checkbox. */
export interface MdCheckboxElement extends HTMLElement {
  checked: boolean;
  indeterminate: boolean;
  disabled: boolean;
}
