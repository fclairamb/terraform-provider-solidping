# Import with `org/statusPageUid/subscriberUid`. The API never returns the URL
# or the signing secret: after importing, the next plan replaces the subscriber
# with the values of the configuration.
terraform import solidping_status_page_endpoint_subscriber.ops \
  acme/0190f3a2-7c1d-7e3b-9a55-2f4f8a1b6c7d/0190f3a2-93b1-7a44-8c02-5e6d7f8a9b0c
