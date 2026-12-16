# A parameter is imported with `org/key`. Importing a secret parameter loses
# the value: the first apply writes the configured value (rotating the secret).
terraform import solidping_org_parameter.api_key acme/vendor_api_key
