export type CheckoutChannel = {
  chain: string;
  chain_name?: string;
  token_standard?: string;
  asset: string;
  contract_address?: string;
  explorer_token_url?: string;
  label: string;
};

export type CheckoutState = {
  order_id: string;
  project_name?: string;
  status: string;
  fiat_currency: string;
  fiat_amount: string;
  chain: string;
  chain_name?: string;
  chain_family?: string;
  token_standard?: string;
  asset: string;
  contract_address?: string;
  decimals?: number;
  evm_chain_id?: number;
  explorer_token_url?: string;
  receive_address: string;
  expected_amount: string;
  paid_amount: string;
  confirmations: number;
  required_confirmations: number;
  tx_hash: string;
  explorer_tx_url?: string;
  remaining_seconds: number;
  expires_at?: string;
  redirect_url?: string;
  available_channels?: CheckoutChannel[];
};

export type Lang = 'zh' | 'en';
export type PayMode = 'transfer' | 'wallet';
export type QrMode = 'address' | 'uri';
