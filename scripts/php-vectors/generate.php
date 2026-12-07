<?php

namespace {
    if ($argc < 2) {
        fwrite(STDERR, "usage: php generate.php <path to alifaraun/laravel-moamalat-pay>\n");
        exit(1);
    }

    set_error_handler(function (int $level, string $message, string $file = '', int $line = 0): bool {
        if ($level & (E_DEPRECATED | E_USER_DEPRECATED)) {
            return true;
        }
        throw new ErrorException($message, 0, $level, $file, $line);
    });

    $GLOBALS['moamalat_config'] = [];
    $GLOBALS['moamalat_time'] = 0;
    $GLOBALS['moamalat_requests'] = [];
    $GLOBALS['moamalat_response'] = [];

    function config(string $key, $default = null)
    {
        $value = $GLOBALS['moamalat_config'];
        foreach (explode('.', $key) as $segment) {
            if (! is_array($value) || ! array_key_exists($segment, $value)) {
                return $default;
            }
            $value = $value[$segment];
        }

        return $value;
    }

    function response(): object
    {
        return new class
        {
            public function json(array $data): array
            {
                return $data;
            }
        };
    }
}

namespace MoamalatPay {
    function time(): int
    {
        return $GLOBALS['moamalat_time'];
    }
}

namespace MoamalatPay\Http\Controllers {
    function time(): int
    {
        return $GLOBALS['moamalat_time'];
    }
}

namespace MoamalatPay\Http\Requests {
    class GenerateSecureKeyRequest
    {
        public function __construct(public $amount, public $merchantReference) {}
    }
}

namespace Illuminate\Routing {
    class Controller {}
}

namespace Illuminate\Support\Facades {
    class Http
    {
        public static function post(string $url, array $data): object
        {
            $GLOBALS['moamalat_requests'][] = ['url' => $url, 'body' => json_encode($data)];

            return new class($GLOBALS['moamalat_response']) implements \ArrayAccess
            {
                public function __construct(private array $body) {}

                public function status(): int
                {
                    return 200;
                }

                public function json(): array
                {
                    return $this->body;
                }

                public function offsetExists(mixed $offset): bool
                {
                    return isset($this->body[$offset]);
                }

                public function offsetGet(mixed $offset): mixed
                {
                    return $this->body[$offset] ?? null;
                }

                public function offsetSet(mixed $offset, mixed $value): void {}

                public function offsetUnset(mixed $offset): void {}
            };
        }
    }
}

namespace {
    $source = rtrim($argv[1], '/').'/src';
    require $source.'/Transaction.php';
    require $source.'/Refund.php';
    require $source.'/Http/Controllers/ConfigController.php';
    require $source.'/Http/Controllers/NotificationController.php';

    function configure(array $merchant): void
    {
        $GLOBALS['moamalat_config'] = ['moamalat-pay' => [
            'merchant_id' => $merchant['merchant_id'],
            'terminal_id' => $merchant['terminal_id'],
            'key' => $merchant['key'],
            'production' => $merchant['production'] ?? false,
            'notification' => ['key' => $merchant['notification_key'] ?? ''],
        ]];
    }

    function lastRequest(): array
    {
        $request = array_pop($GLOBALS['moamalat_requests']);

        return ['url' => $request['url'], 'body' => json_decode($request['body'], true)];
    }

    $merchants = [
        ['merchant_id' => '10004188779', 'terminal_id' => '49077229', 'key' => '39353638663431622D303136622D343235322D623330632D383361633838383965373965'],
        ['merchant_id' => '10081014649', 'terminal_id' => '99179395', 'key' => '3a488a89b3f7993476c252f017c488bb', 'production' => true],
        ['merchant_id' => '1', 'terminal_id' => '2', 'key' => ''],
    ];

    $checkouts = [];
    $cases = [
        [0, 1700000000, 1000, ''],
        [0, 1700000001, 1, 'order-42'],
        [1, 1764000000, 250000, 'طلب-٧'],
        [1, 1764000000, 999999999999, 'a&b=c'],
        [2, 0, 5, null],
    ];
    foreach ($cases as [$merchant, $time, $amount, $reference]) {
        configure($merchants[$merchant]);
        $GLOBALS['moamalat_time'] = $time;
        $result = (new MoamalatPay\Http\Controllers\ConfigController)->generateSecureKey(
            new MoamalatPay\Http\Requests\GenerateSecureKeyRequest($amount, $reference)
        );
        $checkouts[] = $merchants[$merchant] + ['time' => $time, 'amount' => $amount, 'merchantReference' => $reference ?? '', 'result' => $result];
    }

    $transactions = [];
    $GLOBALS['moamalat_response'] = ['TotalCountAllTransaction' => 1, 'Transactions' => [['DateTransactions' => [['Status' => 'Approved', 'AmountTrxn' => '1000', 'CardNo' => '639499XXXXXX2740']]]]];
    foreach ([[0, 1700000000, '224601434990', ''], [1, 1764000000, '', '475217323'], [0, 1700000123, '224601434990', '475217323']] as [$merchant, $time, $network, $reference]) {
        configure($merchants[$merchant]);
        $GLOBALS['moamalat_time'] = $time;
        $transaction = new MoamalatPay\Transaction($network, $reference);
        $transactions[] = $merchants[$merchant] + [
            'time' => $time,
            'networkReference' => $network,
            'merchantReference' => $reference,
            'request' => lastRequest(),
            'checkApproved' => [
                'none' => $transaction->checkApproved(),
                'amount' => $transaction->checkApproved(1000),
                'wrongAmount' => $transaction->checkApproved(999),
                'card' => $transaction->checkApproved(1000, '639499XXXXXX2740'),
                'wrongCard' => $transaction->checkApproved(1000, '639499XXXXXX0000'),
            ],
        ];
    }

    $refunds = [];
    $GLOBALS['moamalat_response'] = ['Success' => true, 'Message' => 'Approved', 'RefNumber' => '1301681'];
    foreach ([[0, 1700000000, 'refundBySystemReference', '1233114', 10], [1, 1764000000, 'refundByNetworkReference', '223414600869', 1000]] as [$merchant, $time, $method, $reference, $amount]) {
        configure($merchants[$merchant]);
        $GLOBALS['moamalat_time'] = $time;
        $refund = (new MoamalatPay\Refund)->{$method}($reference, $amount);
        $refunds[] = $merchants[$merchant] + ['time' => $time, 'method' => $method, 'reference' => $reference, 'amount' => $amount, 'request' => lastRequest(), 'refNumber' => $refund->getRefNumber()];
    }

    $verifier = new class extends MoamalatPay\Http\Controllers\NotificationController
    {
        public function verify(array $input): bool
        {
            return $this->validateSecureHas(
                $input['SecureHash'] ?? null,
                $input['Amount'] ?? null,
                $input['Currency'] ?? null,
                $input['DateTimeLocalTrxn'] ?? null,
                $input['MerchantId'] ?? null,
                $input['TerminalId'] ?? null,
            );
        }
    };

    $notificationKey = '39353638663431622D303136622D343235322D623330632D383361633838383965373965';
    $fixture = file_get_contents(rtrim($argv[1], '/').'/tests/_fixtures/transactions/verfied.json');
    $sign = function (string $key, array $input): string {
        $message = "Amount={$input['Amount']}&Currency={$input['Currency']}&DateTimeLocalTrxn={$input['DateTimeLocalTrxn']}&MerchantId={$input['MerchantId']}&TerminalId={$input['TerminalId']}";

        return strtoupper(hash_hmac('sha256', $message, pack('H*', $key)));
    };
    $base = ['MerchantId' => '10004188779', 'TerminalId' => '49077229', 'DateTimeLocalTrxn' => '20220903014410', 'Amount' => '1000', 'Currency' => '434'];
    $notificationCases = [
        ['fixture', $notificationKey, $fixture],
        ['wrong hash', $notificationKey, json_encode(['SecureHash' => 'Invaild hash for testing unverfied'] + json_decode($fixture, true))],
        ['missing hash', $notificationKey, json_encode($base)],
        ['lowercase hash', $notificationKey, json_encode(['SecureHash' => strtolower($sign($notificationKey, $base))] + $base)],
        ['integer amount', $notificationKey, '{"MerchantId":10004188779,"TerminalId":49077229,"DateTimeLocalTrxn":20220903014410,"Amount":1000,"Currency":434,"SecureHash":"'.$sign($notificationKey, ['Amount' => 1000] + $base).'"}'],
        ['decimal amount', $notificationKey, '{"MerchantId":"10004188779","TerminalId":"49077229","DateTimeLocalTrxn":"20220903014410","Amount":1000.50,"Currency":"434","SecureHash":"'.$sign($notificationKey, ['Amount' => 1000.5] + $base).'"}'],
        ['exponent amount', $notificationKey, '{"MerchantId":"10004188779","TerminalId":"49077229","DateTimeLocalTrxn":"20220903014410","Amount":1e20,"Currency":"434","SecureHash":"'.$sign($notificationKey, ['Amount' => 1e20] + $base).'"}'],
        ['null fields', $notificationKey, '{"Amount":null,"Currency":null,"SecureHash":"'.$sign($notificationKey, ['Amount' => '', 'Currency' => '', 'DateTimeLocalTrxn' => '', 'MerchantId' => '', 'TerminalId' => '']).'"}'],
        ['boolean field', $notificationKey, '{"MerchantId":"10004188779","TerminalId":"49077229","DateTimeLocalTrxn":"20220903014410","Amount":true,"Currency":false,"SecureHash":"'.$sign($notificationKey, ['Amount' => '1', 'Currency' => ''] + $base).'"}'],
        ['odd length key', 'abc', json_encode(['SecureHash' => $sign('abc', $base)] + $base)],
        ['empty key', '', json_encode(['SecureHash' => $sign('', $base)] + $base)],
        ['illegal key', 'zz12', json_encode(['SecureHash' => strtoupper(hash_hmac('sha256', 'x', 'y'))] + $base)],
        ['unicode', $notificationKey, json_encode(['MerchantId' => 'تاجر'] + $base + ['SecureHash' => $sign($notificationKey, ['MerchantId' => 'تاجر'] + $base)])],
    ];
    $notifications = [];
    foreach ($notificationCases as [$name, $key, $body]) {
        $GLOBALS['moamalat_config'] = ['moamalat-pay' => ['notification' => ['key' => $key]]];
        $notifications[] = ['name' => $name, 'key' => $key, 'body' => $body, 'verified' => $verifier->verify(json_decode($body, true))];
    }

    $strings = [];
    foreach (['0', '-0', '100', '1000.0', '1000.50', '0.1', '1e2', '1e20', '1e-5', '0.00001234', '1.23456789012345678', '123456789012345.0', '99999999999999', '99999999999999.5', '12345678901234567890', '-1.5', '-0.0', '3.14159265358979', 'true', 'false', 'null', '"text"', '[1]', '{"a":1}'] as $json) {
        $strings[] = ['json' => $json, 'string' => @(string) (is_array($decoded = json_decode($json, true)) ? 'Array' : $decoded)];
    }

    $integers = [];
    foreach (['1000', '+5', '-5', '0', '01', '1.0', '1e3', ' 7', '7 ', 'abc', '', '9223372036854775807', '9223372036854775808'] as $value) {
        $integers[] = ['value' => $value, 'valid' => filter_var($value, FILTER_VALIDATE_INT) !== false];
    }

    echo json_encode([
        'generator' => 'scripts/php-vectors/generate.php',
        'checkouts' => $checkouts,
        'transactions' => $transactions,
        'refunds' => $refunds,
        'notifications' => $notifications,
        'strings' => $strings,
        'integers' => $integers,
    ], JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE)."\n";
}
