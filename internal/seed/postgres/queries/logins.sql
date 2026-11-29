-- Supply operator-owned Inputs and enable the provider/login explicitly.
-- Talaland's old code had no login implementation; only named credentials are
-- referenced by its fetchers. Never invent a login URL or ship account secrets.
INSERT INTO logins (provider_id,is_active,inputs,steps,outputs,auto_login)
SELECT p.id,FALSE,$json$
{
  "username": "",
  "password": "",
  "shopkeeperid": ""
}
$json$::jsonb,$json$
[
  {
    "Code": "login",
    "Request": {
      "Method": "POST",
      "URL": "https://pnl.mirrokni.ir/auth/LoginPass",
      "Headers": {
        "Content-Type": [
          "application/json"
        ]
      },
      "Query": {},
      "Body": "{\"CaptchaToken\":\"\",\"UserName\":{{ json .Inputs.username }},\"Password\":{{ json .Inputs.password }},\"RememberMe\":false}",
      "Timeout": 10000000000
    },
    "Success": {
      "StatusCodes": [
        200
      ]
    },
    "Capture": [
      {
        "Name": "token",
        "Selector": {
          "Source": "json_path",
          "Path": "$.Data.user.token"
        },
        "Required": false
      }
    ]
  },
  {
    "Code": "end_sessions",
    "When": {
      "Step": "login",
      "Match": {
        "Checks": [
          {
            "Selector": {
              "Source": "json_path",
              "Path": "$.Data.user"
            },
            "Operator": "absent_or_null"
          }
        ]
      }
    },
    "Request": {
      "Method": "POST",
      "URL": "https://pnl.mirrokni.ir/Auth/EndSessions",
      "Headers": {
        "Content-Type": [
          "application/json"
        ]
      },
      "Query": {},
      "Body": "{\"CaptchaToken\":\"\",\"UserName\":{{ json .Inputs.username }},\"Password\":{{ json .Inputs.password }},\"RememberMe\":false}",
      "Timeout": 10000000000
    },
    "Success": {
      "StatusCodes": [
        200
      ]
    },
    "Capture": [
      {
        "Name": "token",
        "Selector": {
          "Source": "json_path",
          "Path": "$.Data.user.token"
        },
        "Required": true
      }
    ]
  },
  {
    "Code": "profile",
    "Request": {
      "Method": "GET",
      "URL": "https://pnlapi.mirrokni.ir/api/Profile/GetProfile",
      "Headers": {
        "Authorization": [
          "Bearer {{ .Values.token }}"
        ],
        "shopkeeperid": [
          "{{ .Inputs.shopkeeperid }}"
        ]
      },
      "Query": {},
      "Body": null,
      "Timeout": 10000000000
    },
    "Success": {
      "StatusCodes": [
        200
      ]
    },
    "Capture": [
      {
        "Name": "session_id",
        "Selector": {
          "Source": "json_path",
          "Path": "$.Data.SessionId"
        },
        "Required": true
      }
    ]
  }
]
$json$::jsonb,$json$
{
  "Authorization": "Bearer {{ .Values.token }}",
  "shopkeeperid": "{{ .Inputs.shopkeeperid }}",
  "SessionId": "{{ .Values.session_id }}"
}
$json$::jsonb,$json$
{
  "Enabled": true,
  "OnMissingCredentials": true,
  "Triggers": [
    {
      "StatusCodes": [
        401,
        403
      ]
    },
    {
      "StatusCodes": [
        200
      ],
      "Checks": [
        {
          "Selector": {
            "Source": "json_path",
            "Path": "$.IsSuccess"
          },
          "Operator": "equal",
          "Value": false
        }
      ]
    }
  ]
}
$json$::jsonb
FROM providers p WHERE p.code='mirrokni'
ON CONFLICT (provider_id) DO NOTHING;
