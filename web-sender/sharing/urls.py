from django.urls import path
from . import views

urlpatterns = [
    path('share/', views.share_file, name='share_file'),
    path('transfers/status/', views.transfer_status, name='transfer_status'),
]
