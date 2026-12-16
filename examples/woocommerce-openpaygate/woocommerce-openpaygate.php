<?php
/**
 * Plugin Name: OpenPayGate for WooCommerce
 * Plugin URI: https://github.com/openpaygate/openpaygate
 * Description: Accept 100% non-custodial multi-chain USDT & USDC payments with 0% transaction fees via your self-hosted OpenPayGate instance.
 * Version: 0.1.0
 * Author: OpenPayGate Contributors
 * License: AGPL-3.0-or-later
 * Requires PHP: 7.4
 * WC requires at least: 6.0
 */

if (!defined('ABSPATH')) {
    exit;
}

add_action('plugins_loaded', 'opg_wc_init_gateway', 11);

function opg_wc_init_gateway() {
    if (!class_exists('WC_Payment_Gateway')) {
        return;
    }

    class WC_Gateway_OpenPayGate extends WC_Payment_Gateway {
        public function __construct() {
            $this->id                 = 'openpaygate';
            $this->method_title       = __('OpenPayGate (USDT / USDC)', 'openpaygate');
            $this->method_description = __('100% non-custodial multi-chain stablecoin checkout powered by your self-hosted OpenPayGate gateway.', 'openpaygate');
            $this->has_fields         = false;
            $this->supports           = array('products');

            $this->init_form_fields();
            $this->init_settings();

            $this->title          = $this->get_option('title', 'USDT / USDC (Non-Custodial)');
            $this->description    = $this->get_option('description', 'Pay directly from your crypto wallet on Tron, Solana, Base, BSC, Ethereum, Polygon, or Arbitrum.');
            $this->gateway_url    = rtrim($this->get_option('gateway_url', ''), '/');
            $this->api_key        = trim($this->get_option('api_key', ''));
            $this->api_secret     = trim($this->get_option('api_secret', ''));
            $this->webhook_secret = trim($this->get_option('webhook_secret', ''));
            $this->default_chain  = trim($this->get_option('default_chain', ''));
            $this->default_asset  = trim($this->get_option('default_asset', ''));

            add_action('woocommerce_update_options_payment_gateways_' . $this->id, array($this, 'process_admin_options'));
            add_action('woocommerce_api_wc_gateway_openpaygate', array($this, 'handle_webhook'));
        }

        public function init_form_fields() {
            $webhook_url = function_exists('WC') ? WC()->api_request_url('wc_gateway_openpaygate') : home_url('/?wc-api=wc_gateway_openpaygate');

            $this->form_fields = array(
                'enabled' => array(
                    'title'   => __('Enable/Disable', 'openpaygate'),
                    'type'    => 'checkbox',
                    'label'   => __('Enable OpenPayGate stablecoin payments', 'openpaygate'),
                    'default' => 'no',
                ),
                'title' => array(
                    'title'   => __('Title', 'openpaygate'),
                    'type'    => 'text',
                    'default' => 'USDT / USDC (Crypto)',
                ),
                'description' => array(
                    'title'   => __('Description', 'openpaygate'),
                    'type'    => 'textarea',
                    'default' => 'Pay with USDT or USDC on Tron, Solana, Base, BSC, Ethereum, Polygon, or Arbitrum.',
                ),
                'gateway_url' => array(
                    'title'       => __('OpenPayGate Base URL', 'openpaygate'),
                    'type'        => 'text',
                    'placeholder' => 'https://pay.yourdomain.com',
                    'description' => sprintf(__('Webhook callback URL (auto-sent per order): <code>%s</code>', 'openpaygate'), esc_html($webhook_url)),
                ),
                'api_key' => array(
                    'title' => __('Project API Key', 'openpaygate'),
                    'type'  => 'text',
                ),
                'api_secret' => array(
                    'title' => __('Project API Secret', 'openpaygate'),
                    'type'  => 'password',
                ),
                'webhook_secret' => array(
                    'title' => __('Project Webhook Secret', 'openpaygate'),
                    'type'  => 'password',
                ),
                'default_chain' => array(
                    'title'       => __('Default Chain (Optional)', 'openpaygate'),
                    'type'        => 'text',
                    'placeholder' => 'Leave blank to let customer choose on checkout',
                    'description' => __('e.g. tron, solana, base, bsc, ethereum, polygon, arbitrum', 'openpaygate'),
                ),
                'default_asset' => array(
                    'title'       => __('Default Asset (Optional)', 'openpaygate'),
                    'type'        => 'text',
                    'placeholder' => 'USDT or USDC',
                ),
            );
        }

        public function process_payment($order_id) {
            $order = wc_get_order($order_id);
            if (!$order) {
                wc_add_notice(__('Order not found.', 'openpaygate'), 'error');
                return array('result' => 'fail');
            }
            if (empty($this->gateway_url) || empty($this->api_key) || empty($this->api_secret)) {
                wc_add_notice(__('OpenPayGate is not configured yet.', 'openpaygate'), 'error');
                return array('result' => 'fail');
            }

            $payload = array(
                'merchant_order_id' => (string) $order->get_id(),
                'fiat_currency'     => strtoupper($order->get_currency()),
                'fiat_amount'       => number_format((float) $order->get_total(), 2, '.', ''),
                'redirect_url'      => $this->get_return_url($order),
                'notify_url'        => WC()->api_request_url('wc_gateway_openpaygate'),
                'metadata'          => array(
                    'wc_order_id'  => $order->get_id(),
                    'wc_order_key' => $order->get_order_key(),
                ),
            );
            if ($this->default_chain !== '' && $this->default_asset !== '') {
                $payload['chain'] = strtolower($this->default_chain);
                $payload['asset'] = strtoupper($this->default_asset);
            }

            $body = wp_json_encode($payload);
            $path = '/v1/orders';
            $ts   = (string) time();
            $sig  = hash_hmac('sha256', $ts . '.POST.' . $path . '.' . $body, $this->api_secret);

            $response = wp_remote_post($this->gateway_url . $path, array(
                'timeout' => 15,
                'headers' => array(
                    'Content-Type'    => 'application/json',
                    'X-API-Key'       => $this->api_key,
                    'X-Timestamp'     => $ts,
                    'X-Signature'     => $sig,
                    'Idempotency-Key' => 'wc-' . $order->get_id() . '-' . $order->get_order_key(),
                ),
                'body' => $body,
            ));

            if (is_wp_error($response)) {
                wc_add_notice(__('Unable to reach OpenPayGate: ', 'openpaygate') . $response->get_error_message(), 'error');
                return array('result' => 'fail');
            }

            $code = wp_remote_retrieve_response_code($response);
            $data = json_decode(wp_remote_retrieve_body($response), true);
            if ($code < 200 || $code >= 300 || empty($data['checkout_url'])) {
                $err_msg = isset($data['error']) ? $data['error'] : ('HTTP ' . $code);
                wc_add_notice(__('OpenPayGate error: ', 'openpaygate') . $err_msg, 'error');
                return array('result' => 'fail');
            }

            $order->update_meta_data('_openpaygate_order_id', sanitize_text_field($data['order_id']));
            $order->update_meta_data('_openpaygate_checkout_url', esc_url_raw($data['checkout_url']));
            $order->update_status('pending', sprintf(__('Awaiting OpenPayGate payment (%s).', 'openpaygate'), sanitize_text_field($data['order_id'])));
            $order->save();

            WC()->cart->empty_cart();

            return array(
                'result'   => 'success',
                'redirect' => $data['checkout_url'],
            );
        }

        public function handle_webhook() {
            $raw_body = file_get_contents('php://input');
            $ts       = isset($_SERVER['HTTP_X_WEBHOOK_TIMESTAMP']) ? trim($_SERVER['HTTP_X_WEBHOOK_TIMESTAMP']) : '';
            $sig      = isset($_SERVER['HTTP_X_WEBHOOK_SIGNATURE']) ? trim($_SERVER['HTTP_X_WEBHOOK_SIGNATURE']) : '';

            if ($ts === '' || $sig === '' || $this->webhook_secret === '') {
                status_header(401);
                echo 'missing signature';
                exit;
            }
            if (!ctype_digit($ts) || abs(time() - (int) $ts) > 300) {
                status_header(401);
                echo 'timestamp expired';
                exit;
            }

            $expected = hash_hmac('sha256', $ts . '.' . $raw_body, $this->webhook_secret);
            if (!hash_equals($expected, strtolower($sig))) {
                status_header(401);
                echo 'invalid signature';
                exit;
            }

            $payload = json_decode($raw_body, true);
            if (!is_array($payload) || empty($payload['event']) || empty($payload['data']['merchant_order_id'])) {
                status_header(400);
                echo 'invalid payload';
                exit;
            }

            $event = (string) $payload['event'];
            $data  = $payload['data'];
            $order = wc_get_order((int) $data['merchant_order_id']);
            if (!$order) {
                status_header(404);
                echo 'order not found';
                exit;
            }
            $stored_opg_id = (string) $order->get_meta('_openpaygate_order_id');
            $incoming_opg_id = isset($data['order_id']) ? (string) $data['order_id'] : '';
            if ($stored_opg_id !== '' && $incoming_opg_id !== '' && !hash_equals($stored_opg_id, $incoming_opg_id)) {
                status_header(409);
                echo 'order id mismatch';
                exit;
            }

            $tx_hash = isset($data['tx_hash']) ? sanitize_text_field($data['tx_hash']) : '';
            $paid    = isset($data['paid_amount']) ? sanitize_text_field($data['paid_amount']) : '';
            $asset   = isset($data['asset']) ? sanitize_text_field($data['asset']) : '';
            $chain   = isset($data['chain']) ? sanitize_text_field($data['chain']) : '';

            if ($event === 'order.paid' || $event === 'order.overpaid') {
                if (!$order->is_paid()) {
                    $order->payment_complete($tx_hash);
                    $order->add_order_note(sprintf(
                        __('OpenPayGate %s confirmed: %s %s on %s (tx: %s)', 'openpaygate'),
                        $event,
                        $paid,
                        $asset,
                        $chain,
                        $tx_hash
                    ));
                }
            } elseif ($event === 'order.underpaid' || $event === 'order.late_paid' || $event === 'order.reorged') {
                $order->update_status('on-hold', sprintf(
                    __('OpenPayGate alert (%s): paid %s %s on %s (tx: %s). Please review in OpenPayGate Admin.', 'openpaygate'),
                    $event,
                    $paid,
                    $asset,
                    $chain,
                    $tx_hash
                ));
            } elseif ($event === 'order.expired' || $event === 'order.cancelled') {
                if ($order->has_status('pending')) {
                    $order->update_status('cancelled', sprintf(__('OpenPayGate order %s.', 'openpaygate'), $event));
                }
            }

            status_header(200);
            echo 'ok';
            exit;
        }
    }

    add_filter('woocommerce_payment_gateways', function ($methods) {
        $methods[] = 'WC_Gateway_OpenPayGate';
        return $methods;
    });
}
