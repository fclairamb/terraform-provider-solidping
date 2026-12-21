# A system parameter is imported with its bare key (it is instance-wide).
# Importing a secret parameter loses the value: the first apply writes the
# configured value (rotating the secret).
terraform import solidping_system_parameter.site_name site.name
